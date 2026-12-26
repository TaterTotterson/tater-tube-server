package api

import (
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
	"strconv"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/testsupport/ccifixture"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestXboxInstallAPI(t *testing.T) {
	for _, fixture := range []string{"iso", "tpak", "cci", "split-cci", "cci-in-tpak"} {
		t.Run(fixture, func(t *testing.T) {
			packed := fixture == "tpak" || fixture == "cci-in-tpak"
			if packed && !taterpak.Available() {
				t.Skip("build taterpak-worker for Xbox archive delivery")
			}

			const sector = 2048
			gameData := append([]byte("XBEH"), bytes.Repeat([]byte{0x21}, xboxdisc.ChunkSize+41)...)
			image := make([]byte, 34*sector+len(gameData))
			descriptor := image[32*sector : 33*sector]
			copy(descriptor, "MICROSOFT*XBOX*MEDIA")
			copy(descriptor[2028:], "MICROSOFT*XBOX*MEDIA")
			binary.LittleEndian.PutUint32(descriptor[20:], 33)
			binary.LittleEndian.PutUint32(descriptor[24:], 32)
			entry := image[33*sector : 34*sector]
			binary.LittleEndian.PutUint32(entry[4:], 34)
			binary.LittleEndian.PutUint32(entry[8:], uint32(len(gameData)))
			entry[13] = byte(len("default.xbe"))
			copy(entry[14:], "default.xbe")
			copy(image[34*sector:], gameData)

			root := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(root, "xbox"), 0755))
			var files []string
			write := func(name string, data []byte) {
				t.Helper()
				rel := "xbox/" + name
				require.NoError(t, os.WriteFile(filepath.Join(root, rel), data, 0600))
				files = append(files, rel)
			}
			switch fixture {
			case "cci", "split-cci", "cci-in-tpak":
				image = append(image, make([]byte, -len(image)&(sector-1))...)
				if fixture == "cci" {
					write("Demo.cci", ccifixture.Encode(image))
				} else {
					// A part boundary falls inside default.xbe and a second
					// falls inside the same streamed frame.
					write("Demo.1.cci", ccifixture.Encode(image[:38*sector]))
					write("Demo.2.CCI", ccifixture.Encode(image[38*sector:100*sector]))
					write("Demo.3.cci", ccifixture.Encode(image[100*sector:]))
				}
			default:
				write("Demo.iso", image)
			}
			if packed {
				out, err := os.OpenRoot(root)
				require.NoError(t, err)
				t.Cleanup(func() { _ = out.Close() })
				_, _, err = taterpak.PackWithMetadata(t.Context(), root, files, out,
					taterpak.Options{Mode: "fast"}, taterpak.Metadata{System: "xbox"})
				require.NoError(t, err)
				for _, rel := range files {
					require.NoError(t, out.Remove(rel))
				}
			}

			cfg := &config.Config{}
			cfg.Metadata.RootPath = t.TempDir()
			cfg.Players.Paired = []config.PlayerConfig{{
				ID: "test", TokenHash: hashTaterSecret("test"), LastSeenAt: time.Now().UTC().Format(time.RFC3339),
			}}
			s := &Server{configManager: &mockConfigManager{cfg: cfg}}
			defer s.games.Paks.Close()
			app := fiber.New()
			s.setupGamePlayers(app.Group("/api"))
			require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root}))
			require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
			require.Empty(t, s.games.Dashboard().Failure)
			get := func(route, token string, status int) ([]byte, http.Header) {
				t.Helper()
				req := httptest.NewRequest("GET", "/api/v1/player/games/"+route, nil)
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				resp, err := app.Test(req, 5000)
				require.NoError(t, err)
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Equal(t, status, resp.StatusCode, "%s: %s", route, body)
				return body, resp.Header
			}

			body, _ := get("catalog?xbox_browse=1&system=xbox", "test", 200)
			var catalog testAPIResponse[gamelibrary.Catalog]
			require.NoError(t, json.Unmarshal(body, &catalog))
			require.Len(t, catalog.Data.Games, 1)
			game := catalog.Data.Games[0]
			require.Len(t, game.Files, 1)
			require.Equal(t, "Demo.iso", game.Files[0].Name)
			require.Equal(t, "Demo", game.Title)
			if fixture == "split-cci" {
				body, _ = get("catalog", "test", 200)
				var full testAPIResponse[gamelibrary.Catalog]
				require.NoError(t, json.Unmarshal(body, &full))
				require.Len(t, full.Data.Games[0].Files, 3)
			}
			if packed {
				index, _ := s.games.Snapshot()
				require.True(t, index.IsPacked(game.Files[0].ID))
			}
			route := "xbox/" + game.ID
			get(route+"/manifest", "", 401)
			manifest, headers := get(route+"/manifest", "test", 200)
			require.Equal(t, "TXI1", string(manifest[:4]))
			require.Equal(t, uint64(len(gameData)), binary.LittleEndian.Uint64(manifest[8:16]))
			require.Equal(t, "default.xbe", string(manifest[22:]))
			version := game.Files[0].Version
			require.Equal(t, version, headers.Get("X-Game-Version"))
			get(route+"/data?version=stale&offset=0", "test", 409)
			get(route+"/data?version="+version+"&offset=9000000000", "test", 416)

			data, headers := get(route+"/data?version="+version+"&offset=0", "test", 200)
			require.Equal(t, gameData[:xboxdisc.ChunkSize], data)
			sum := sha256.Sum256(data)
			require.Equal(t, hex.EncodeToString(sum[:]), headers.Get("X-Game-SHA256"))
			resumed, _ := get(route+"/data?version="+version+"&offset=1048576", "test", 200)
			require.Equal(t, gameData[xboxdisc.ChunkSize:], resumed)

			get(route+"/stream?version="+version+"&offset=0", "", 401)
			get(route+"/stream?version=stale&offset=0", "test", 409)
			get(route+"/stream?version="+version+"&offset=9000000000", "test", 416)
			for _, offset := range []int{0, 3, xboxdisc.ChunkSize + 17} {
				wire, headers := get(route+"/stream?version="+version+"&offset="+strconv.Itoa(offset), "test", 200)
				require.Equal(t, "xbox-install-v1", headers.Get("X-Tater-Output"))
				require.Equal(t, version, headers.Get("X-Game-Version"))
				require.Equal(t, strconv.Itoa(len(wire)), headers.Get("Content-Length"))
				for pos := offset; pos < len(gameData); {
					size := min(xboxdisc.ChunkSize, len(gameData)-pos)
					block := gameData[pos : pos+size]
					sum := sha256.Sum256(block)
					require.GreaterOrEqual(t, len(wire), sha256.Size+size)
					require.Equal(t, sum[:], wire[:sha256.Size])
					require.Equal(t, block, wire[sha256.Size:sha256.Size+size])
					wire = wire[sha256.Size+size:]
					pos += size
				}
				require.Empty(t, wire)
			}
			if fixture == "split-cci" {
				changed := filepath.Join(root, files[1])
				modified := time.Now().Add(time.Minute)
				require.NoError(t, os.Chtimes(changed, modified, modified))
				get(route+"/manifest", "test", 409)
			}
			if fixture == "iso" {
				path := filepath.Join(root, "xbox/Demo.iso")
				file, err := os.Open(path)
				require.NoError(t, err)
				t.Cleanup(func() { _ = file.Close() })
				layout, err := xboxdisc.Parse(file, int64(len(image)))
				require.NoError(t, err)
				frame := make([]byte, sha256.Size+xboxdisc.ChunkSize)
				stream := &xboxInstallStream{
					source: file, layout: layout, version: version, frame: make([]byte, len(frame)),
				}
				_, err = io.ReadFull(stream, frame)
				require.NoError(t, err)
				modified := time.Now().Add(time.Minute)
				require.NoError(t, os.Chtimes(path, modified, modified))
				_, err = stream.Read(frame)
				require.ErrorContains(t, err, "Xbox disc changed during transfer")
			}
		})
	}
}
