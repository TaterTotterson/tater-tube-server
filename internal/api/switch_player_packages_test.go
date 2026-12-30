package api

import (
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
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestSwitchPlayerBundleUsesPairedCatalog(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"base":    "Sample [0100D870045B6000][v0].nsp",
		"updates": "Sample [0100D870045B6800][v65536].nsp",
		"dlc":     "Sample [Extra] [0100D870045B7001][v0].nsp",
	}
	for folder, name := range files {
		p := filepath.Join(root, "nintendo", "switch", "nsp", folder, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0700))
		require.NoError(t, os.WriteFile(p, []byte("PFS0 fixture"), 0600))
	}
	const token = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	cfg := &config.Config{}
	cfg.Players.Paired = []config.PlayerConfig{{ID: "switch", TokenHash: hashTaterSecret(token)}}
	s := &Server{config: &Config{DataDir: t.TempDir(), Prefix: "/api"},
		configManager: &mockConfigManager{cfg: cfg}}
	defer s.games.Paks.Close()
	settings := gamelibrary.Settings{Root: root}
	require.True(t, s.games.Start(s.gameDir(), &settings))
	require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
	idx, _ := s.games.Snapshot()
	var id string
	for _, game := range idx.Catalog.Games {
		if gamelibrary.SwitchBaseGame(game) {
			id = game.Files[0].ID
		}
	}
	require.NotEmpty(t, id)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	s.setupGamePlayers(app.Group("/api"))
	catReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/player/games/catalog?system=switch&xbox_browse=1&switch_base=1", nil)
	catReq.Header.Set("Authorization", "Bearer "+token)
	catRes, err := app.Test(catReq)
	require.NoError(t, err)
	defer catRes.Body.Close()
	require.Equal(t, http.StatusOK, catRes.StatusCode)
	var catalog struct {
		Data struct {
			Games []gamelibrary.Game `json:"games"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(catRes.Body).Decode(&catalog))
	require.Len(t, catalog.Data.Games, 1)
	require.Equal(t, "nsp/base", catalog.Data.Games[0].Folder)
	require.NotNil(t, catalog.Data.Games[0].SwitchInstall)
	require.Len(t, catalog.Data.Games[0].SwitchInstall.Packages, 3)
	server := httptest.NewServer(s.SwitchPlayerPackageHandler())
	defer server.Close()
	req, err := http.NewRequest(http.MethodGet, server.URL+SwitchPlayerBundlePath+id, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := server.Client().Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var body struct {
		Data gamelibrary.SwitchBundle `json:"data"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	require.Len(t, body.Data.Packages, 3)
	require.Equal(t, []string{"base", "update", "dlc"}, []string{
		body.Data.Packages[0].Role, body.Data.Packages[1].Role, body.Data.Packages[2].Role})
}

func TestSwitchPlayerPackageRanges(t *testing.T) {
	root := t.TempDir()
	packagePath := filepath.Join(root, "nintendo", "switch", "base", "Example.nsp")
	require.NoError(t, os.MkdirAll(filepath.Dir(packagePath), 0700))
	require.NoError(t, os.WriteFile(packagePath, []byte("0123456789"), 0600))
	otherPath := filepath.Join(root, "Nintendo", "NES", "Other.nes")
	require.NoError(t, os.MkdirAll(filepath.Dir(otherPath), 0700))
	require.NoError(t, os.WriteFile(otherPath, []byte("not a Switch package"), 0600))

	const playerToken = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	playerCfg := &config.Config{}
	playerCfg.Players.Paired = []config.PlayerConfig{{ID: "switch", TokenHash: hashTaterSecret(playerToken)}}
	s := &Server{config: &Config{DataDir: t.TempDir(), Prefix: "/api"},
		configManager: &mockConfigManager{cfg: playerCfg}}
	defer s.games.Paks.Close()
	settings := gamelibrary.Settings{Root: root}
	require.True(t, s.games.Start(s.gameDir(), &settings))
	require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
	require.Empty(t, s.games.Dashboard().Failure)
	idx, _ := s.games.Snapshot()
	var switchID, otherID string
	for _, game := range idx.Catalog.Games {
		if len(game.Files) == 0 {
			continue
		}
		switch game.System {
		case "switch":
			switchID = game.Files[0].ID
		case "nes":
			otherID = game.Files[0].ID
		}
	}
	require.NotEmpty(t, switchID)
	require.NotEmpty(t, otherID)
	server := httptest.NewServer(s.SwitchPlayerPackageHandler())
	defer server.Close()
	request := func(id, token, byteRange string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, server.URL+SwitchPlayerPackagePath+id, nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		return res
	}

	res := request(switchID, playerToken, "bytes=3-6")
	require.Equal(t, http.StatusPartialContent, res.StatusCode)
	require.Equal(t, "bytes 3-6/10", res.Header.Get("Content-Range"))
	require.Equal(t, "4", res.Header.Get("Content-Length"))
	require.NotEmpty(t, res.Header.Get("X-Game-Version"))
	data, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, "3456", string(data))
	require.NoError(t, res.Body.Close())

	res = request(switchID, playerToken, "")
	require.Equal(t, http.StatusOK, res.StatusCode)
	data, err = io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, "0123456789", string(data))
	require.NoError(t, res.Body.Close())

	for _, tc := range []struct {
		id, token, byteRange string
		status               int
	}{
		{switchID, "", "", http.StatusUnauthorized},
		{switchID, strings.Repeat("0", 64), "", http.StatusUnauthorized},
		{otherID, playerToken, "", http.StatusNotFound},
		{switchID, playerToken, "bytes=20-", http.StatusRequestedRangeNotSatisfiable},
	} {
		res = request(tc.id, tc.token, tc.byteRange)
		require.Equal(t, tc.status, res.StatusCode)
		require.NoError(t, res.Body.Close())
	}
}
