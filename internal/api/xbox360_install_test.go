package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestXbox360InstallAPI(t *testing.T) {
	for _, format := range []string{"raw", "tpak", "managed"} {
		t.Run(format, func(t *testing.T) {
			if format != "raw" && !taterpak.Available() {
				t.Skip("build taterpak-worker for Xbox 360 archive delivery")
			}
			root := t.TempDir()
			const packagePath = "xbox360/Sample Game/00007000/0123456789ABCDEF"
			disc := bytes.Repeat([]byte("test"), xbox360ChunkSize/4+2)
			trailer := []byte("last part")
			header := make([]byte, 0xb000)
			copy(header, "LIVE")
			binary.BigEndian.PutUint32(header[0x340:], 0xad0e)
			binary.BigEndian.PutUint32(header[0x344:], 0x7000)
			binary.BigEndian.PutUint32(header[0x360:], 0x1020abcd)
			binary.BigEndian.PutUint32(header[0x39d:], 2)
			binary.BigEndian.PutUint64(header[0x3a1:], uint64(len(disc)+len(trailer)))
			members := []struct {
				name string
				data []byte
			}{{packagePath, header}, {packagePath + ".data/Data0000", disc}, {packagePath + ".data/Data0001", trailer}}
			out, err := os.OpenRoot(root)
			require.NoError(t, err)
			defer out.Close()
			for i, member := range members {
				require.NoError(t, out.MkdirAll(filepath.Dir(member.name), 0700))
				require.NoError(t, out.WriteFile(member.name, member.data, 0600))
				// Keep the second data part raw to check a mixed package as well.
				if format == "tpak" && i < 2 {
					_, _, err = taterpak.PackWithMetadata(t.Context(), root, []string{member.name}, out,
						taterpak.Options{Mode: "fast"}, taterpak.Metadata{System: "xbox360"})
					require.NoError(t, err)
					require.NoError(t, out.Remove(member.name))
				}
			}
			// A raw ISO and a header without its data are excluded from the GoD catalog.
			require.NoError(t, out.WriteFile("xbox360/disc.iso", []byte("iso"), 0600))
			require.NoError(t, out.WriteFile("xbox360/Sample Game/00007000/ABCD1234", header, 0600))

			cfg := &config.Config{}
			cfg.Metadata.RootPath = t.TempDir()
			cfg.Players.Paired = []config.PlayerConfig{{ID: "test", TokenHash: hashTaterSecret("test")}}
			s := &Server{configManager: &mockConfigManager{cfg: cfg}}
			defer s.games.Paks.Close()
			app := fiber.New()
			s.setupGamePlayers(app.Group("/api"))
			app.Get("/game-library/taterpak/:id/:format", s.handleGameDownload)
			require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root, OnlineCovers: true}))
			require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 30*time.Second, 10*time.Millisecond)
			require.Empty(t, s.games.Dashboard().Failure)
			if format == "managed" {
				require.NoError(t, s.games.Manage(t.Context(), s.gameDir(), gamelibrary.ManagementRequest{
					Action: "manage", System: "xbox360", Revision: s.games.Dashboard().PackingRevision,
				}))
				require.Eventually(t, func() bool { return !s.games.Dashboard().Packing.Running }, 30*time.Second, 10*time.Millisecond)
				require.Empty(t, s.games.Dashboard().Packing.Failure)
				require.Equal(t, 1, s.games.Dashboard().Packing.Packed)
			}

			get := func(route, token string, status int) ([]byte, http.Header) {
				t.Helper()
				req := httptest.NewRequest("GET", "/api/v1/player/games/xbox360/"+route, nil)
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				res, err := app.Test(req, 5000)
				require.NoError(t, err)
				defer res.Body.Close()
				data, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.Equal(t, status, res.StatusCode, "%s: %s", route, data)
				return data, res.Header
			}
			get("catalog", "", 401)
			data, _ := get("catalog", "test", 200)
			var catalog testAPIResponse[struct {
				Games []struct {
					gamelibrary.Game
					Install struct {
						TitleID string `json:"titleId"`
						Header  string `json:"header"`
						Sizes   []int  `json:"sizes"`
					} `json:"install"`
				} `json:"games"`
			}]
			require.NoError(t, json.Unmarshal(data, &catalog))
			require.Len(t, catalog.Data.Games, 1)
			game := catalog.Data.Games[0]
			require.Equal(t, "Sample Game", game.Title)
			require.True(t, len(game.Art) > 64 && game.Art[64:] == "-x360db1", game.Art)
			require.Equal(t, "1020ABCD", game.Install.TitleID)
			require.Equal(t, "0123456789ABCDEF", game.Install.Header)
			require.Equal(t, []int{len(header), len(disc), len(trailer)}, game.Install.Sizes)
			manifest, headers := get(game.ID+"/manifest", "test", 200)
			require.Len(t, manifest, 64)
			require.Equal(t, "GOD11020ABCD", string(manifest[:12]))
			require.Equal(t, "0123456789ABCDEF", string(bytes.TrimRight(manifest[12:50], "\x00")))
			require.Equal(t, uint16(3), binary.BigEndian.Uint16(manifest[50:]))
			for i, member := range members {
				require.Equal(t, uint32(len(member.data)), binary.BigEndian.Uint32(manifest[52+i*4:]))
			}
			version := headers.Get("X-Game-Version")
			get(game.ID+"/data?part=1&offset=0&version=stale", "test", 409)
			get(game.ID+"/data?part=3&offset=0&version="+version, "test", 400)
			get(game.ID+"/data?part=0&offset=1048576&version="+version, "test", 416)
			base := game.ID + "/data?version=" + version
			got, _ := get(base+"&part=0&offset=0", "test", 200)
			require.Equal(t, header, got)
			got, headers = get(base+"&part=1&offset=0", "test", 200)
			require.Equal(t, disc[:xbox360ChunkSize], got)
			sum := sha256.Sum256(got)
			require.Equal(t, hex.EncodeToString(sum[:]), headers.Get("X-Game-SHA256"))
			got, _ = get(base+"&part=1&offset=1048576", "test", 200)
			require.Equal(t, disc[xbox360ChunkSize:], got)
			got, _ = get(base+"&part=2&offset=0", "test", 200)
			require.Equal(t, trailer, got)
			if format == "managed" {
				req := httptest.NewRequest("GET", "/game-library/taterpak/"+game.ID+"/tpak", nil)
				res, err := app.Test(req, 5000)
				require.NoError(t, err)
				defer res.Body.Close()
				require.Equal(t, http.StatusOK, res.StatusCode)
				require.Equal(t, "application/zip", res.Header.Get("Content-Type"))
				blob, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				z, err := zip.NewReader(bytes.NewReader(blob), int64(len(blob)))
				require.NoError(t, err)
				require.Len(t, z.File, len(members))
				for i, member := range members {
					rel := strings.TrimPrefix(member.name, filepath.ToSlash(filepath.Dir(packagePath))+"/") + ".tpak"
					require.Equal(t, rel, z.File[i].Name)
					f, err := z.File[i].Open()
					require.NoError(t, err)
					payload, err := io.ReadAll(f)
					require.NoError(t, f.Close())
					require.NoError(t, err)
					want, err := out.ReadFile(member.name + ".tpak")
					require.NoError(t, err)
					require.Equal(t, want, payload)
				}
			}
		})
	}
}
