package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestXbox360ArcadeAPI(t *testing.T) {
	for _, format := range []string{"raw", "tpak"} {
		t.Run(format, func(t *testing.T) {
			if format == "tpak" && !taterpak.Available() {
				t.Skip("build taterpak-worker for Arcade archive delivery")
			}
			root := t.TempDir()
			const packagePath = "xbox360/Arcade Sample [584109D8]/000D0000/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			packageData := make([]byte, xbox360ChunkSize+123)
			for i := range packageData {
				packageData[i] = byte(i)
			}
			copy(packageData, "LIVE")
			binary.BigEndian.PutUint32(packageData[0x340:], 0xad0e)
			binary.BigEndian.PutUint32(packageData[0x344:], 0xd0000)
			binary.BigEndian.PutUint32(packageData[0x360:], 0x584109d8)
			out, err := os.OpenRoot(root)
			require.NoError(t, err)
			defer out.Close()
			require.NoError(t, out.MkdirAll(filepath.Dir(packagePath), 0700))
			require.NoError(t, out.WriteFile(packagePath, packageData, 0600))
			if format == "tpak" {
				_, _, err = taterpak.PackWithMetadata(t.Context(), root, []string{packagePath}, out,
					taterpak.Options{Mode: "fast"}, taterpak.Metadata{System: "xbox360"})
				require.NoError(t, err)
				require.NoError(t, out.Remove(packagePath))
			}

			cfg := &config.Config{}
			cfg.Metadata.RootPath = t.TempDir()
			cfg.Players.Paired = []config.PlayerConfig{{ID: "test", TokenHash: hashTaterSecret("test")}}
			s := &Server{configManager: &mockConfigManager{cfg: cfg}}
			defer s.games.Paks.Close()
			app := fiber.New()
			s.setupGamePlayers(app.Group("/api"))
			app.Post("/api/v1/player/games/playback", s.handleGamePlaybackReport)
			require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root}))
			require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
			require.Empty(t, s.games.Dashboard().Failure)

			get := func(route, token string, status int) ([]byte, http.Header) {
				t.Helper()
				req := httptest.NewRequest("GET", "/api/v1/player/games/xbox360/arcade/"+route, nil)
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
					ID      string `json:"id"`
					Kind    string `json:"kind"`
					Install struct {
						TitleID string  `json:"titleId"`
						Header  string  `json:"header"`
						Sizes   []int64 `json:"sizes"`
					} `json:"install"`
				} `json:"games"`
			}]
			require.NoError(t, json.Unmarshal(data, &catalog))
			require.Len(t, catalog.Data.Games, 1)
			game := catalog.Data.Games[0]
			require.Equal(t, "arcade", game.Kind)
			require.Equal(t, "584109D8", game.Install.TitleID)
			require.Equal(t, filepath.Base(packagePath), game.Install.Header)
			require.Equal(t, []int64{int64(len(packageData))}, game.Install.Sizes)
			manifest, headers := get(game.ID+"/manifest", "test", 200)
			require.Len(t, manifest, 59)
			require.Equal(t, "ARC1584109D8", string(manifest[:12]))
			require.Equal(t, game.Install.Header, string(bytes.TrimRight(manifest[12:55], "\x00")))
			require.Equal(t, uint32(len(packageData)), binary.BigEndian.Uint32(manifest[55:]))
			version := headers.Get("X-Game-Version")
			get(game.ID+"/data?version=stale&offset=0", "test", 409)
			get(game.ID+"/data?version="+version+"&offset=1", "test", 400)
			for offset := 0; offset < len(packageData); offset += xbox360ChunkSize {
				got, headers := get(game.ID+"/data?version="+version+"&offset="+
					fmt.Sprint(offset), "test", 200)
				end := min(offset+xbox360ChunkSize, len(packageData))
				require.Equal(t, packageData[offset:end], got)
				sum := sha256.Sum256(got)
				require.Equal(t, hex.EncodeToString(sum[:]), headers.Get("X-Game-SHA256"))
			}
			postPlayback := func(report gamePlaybackReport, status int) {
				t.Helper()
				body, err := json.Marshal(report)
				require.NoError(t, err)
				req := httptest.NewRequest("POST", "/api/v1/player/games/playback", bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer test")
				req.Header.Set("Content-Type", "application/json")
				res, err := app.Test(req)
				require.NoError(t, err)
				res.Body.Close()
				require.Equal(t, status, res.StatusCode)
			}
			report := gamePlaybackReport{SessionID: "arcade", StartedAtMS: 1000,
				State: "playing", System: "xbox360", XboxTitleID: "584109D8"}
			postPlayback(report, 204)
			active, ok := s.gamePlayback.active("test", time.Now())
			require.True(t, ok)
			require.Equal(t, game.ID, active.GameID)
			require.Equal(t, "Arcade Sample", active.Title)
			report.SessionID, report.StartedAtMS, report.XboxTitleID = "local", 2000, "DEADBEEF"
			postPlayback(report, 204)
			active, ok = s.gamePlayback.active("test", time.Now())
			require.True(t, ok)
			require.Equal(t, "Xbox 360 DEADBEEF", active.Title)
			require.Len(t, active.GameID, 64)
			report.XboxTitleID = "bad"
			postPlayback(report, 400)
		})
	}
}
