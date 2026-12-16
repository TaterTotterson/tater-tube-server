package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestGamePlayerLibrary(t *testing.T) {
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	for _, player := range []string{"one", "two"} {
		cfg.Players.Paired = append(cfg.Players.Paired, config.PlayerConfig{ID: player, TokenHash: hashTaterSecret(player), LastSeenAt: time.Now().UTC().Format(time.RFC3339)})
	}
	server := &Server{configManager: &mockConfigManager{cfg: cfg}}
	server.setupGamePlayers(app.Group("/api"))
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "NES"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "NES", "Fixture.nes"), []byte("example game"), 0600))
	bios := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bios, "test.bin"), []byte("example bios"), 0600))
	server.games.Start(server.gameDir(), &gamelibrary.Settings{Root: root, BIOS: bios})
	require.Eventually(t, func() bool { return server.games.Dashboard().Games == 1 }, time.Second, time.Millisecond)
	get := func(route, token string, status int) []byte {
		req := httptest.NewRequest("GET", "/api/v1/player/games/"+route, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		r, err := app.Test(req)
		require.NoError(t, err)
		defer r.Body.Close()
		require.Equal(t, status, r.StatusCode)
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		return body
	}
	get("catalog", "", 401)
	body := get("catalog", "one", 200)
	require.False(t, strings.Contains(string(body), root))
	var c testAPIResponse[gamelibrary.Catalog]
	require.NoError(t, json.Unmarshal(body, &c))
	require.Len(t, c.Data.Games, 1)
	route := "files/" + c.Data.Games[0].Files[0].ID
	get(route, "", 401)
	get("files/unknown", "one", 404)
	require.Equal(t, "example game", string(get(route, "one", 200)))
	get("sync/controller/profile", "invalid", 401)
	// Optional end-to-end test with the Qt client executable from either repo.
	if binary := os.Getenv("TATER_GAME_TEST_CLIENT"); binary != "" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		go func() { _ = app.Listener(ln) }()
		defer app.Shutdown()
		cmd := exec.Command(binary, "pairedPlayers")
		cmd.Env = append(os.Environ(), "TATER_GAME_FIXTURE=http://"+ln.Addr().String())
		result, err := cmd.CombinedOutput()
		t.Log(string(result))
		require.NoError(t, err)
	}
	cfg.Players.Paired[0].RevokedAt = time.Now().Format(time.RFC3339)
	get(route, "one", 401)
}
