package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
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

func TestGameLibraryPersistsAcrossServerUpdates(t *testing.T) {
	dataDir := t.TempDir()
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	manager := &mockConfigManager{cfg: cfg}
	old := &Server{configManager: manager}
	roms, bios := t.TempDir(), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(roms, "Custom"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "Custom", "Game.nes"), []byte("game"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(bios, "firmware.bin"), []byte("firmware"), 0600))
	settings := gamelibrary.Settings{Root: roms, BIOS: bios, Mappings: map[string]string{"Custom": "nes"}}
	require.True(t, old.games.Start(old.gameDir(), &settings))
	require.Eventually(t, func() bool { return old.games.Dashboard().Games == 1 }, time.Second, time.Millisecond)
	index, legacyDir := old.games.Snapshot()
	gameID := index.Catalog.Games[0].ID
	favorite := true
	_, err := old.games.Activity([]gamelibrary.Event{{Game: gameID, ID: "favorite-game-event", Favorite: &favorite}})
	require.NoError(t, err)
	_, saveRevision, err := old.games.Blob("player", gameID, "sram", "new", []byte("save"), true)
	require.NoError(t, err)
	_, _, err = old.games.Blob("player", "controller", "profile", "new", []byte("mapping"), true)
	require.NoError(t, err)

	start := func() *Server {
		t.Helper()
		s := &Server{config: &Config{DataDir: dataDir}, configManager: manager}
		s.startGameLibrary(t.Context())
		require.NoError(t, s.gameStorageErr)
		require.Equal(t, filepath.Join(dataDir, "game-library"), s.gameDir())
		require.Eventually(t, func() bool { return s.games.Dashboard().Games == 1 }, time.Second, time.Millisecond)
		return s
	}
	s := start()
	require.Equal(t, settings, s.games.Dashboard().Settings)
	require.FileExists(t, filepath.Join(legacyDir, "settings.json"))

	// A dashboard save must survive the next restart independently of the metadata root.
	settings.Automatic = true
	settings.OnlineCovers = true
	body, err := json.Marshal(settings)
	require.NoError(t, err)
	app := fiber.New()
	app.Post("/api/game-library", s.handleGameDashboard)
	req := httptest.NewRequest("POST", "/api/game-library", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	require.Eventually(t, func() bool { return s.games.Dashboard().Settings.Automatic }, time.Second, time.Millisecond)

	cfg.Metadata.RootPath = t.TempDir()
	restarted := start()
	require.Equal(t, settings, restarted.games.Dashboard().Settings)
	require.Equal(t, 1, restarted.games.Dashboard().BIOS)
	activity, err := restarted.games.Activity(nil)
	require.NoError(t, err)
	require.True(t, activity[gameID].Favorite)
	save, revision, err := restarted.games.Blob("player", gameID, "sram", "", nil, false)
	require.NoError(t, err)
	require.Equal(t, saveRevision, revision)
	require.Equal(t, "save", string(save))
	profile, _, err := restarted.games.Blob("player", "controller", "profile", "", nil, false)
	require.NoError(t, err)
	require.Equal(t, "mapping", string(profile))
}

func TestGamePlayerLibrary(t *testing.T) {
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	for _, player := range []string{"one", "two"} {
		cfg.Players.Paired = append(cfg.Players.Paired, config.PlayerConfig{ID: player, TokenHash: hashTaterSecret(player), LastSeenAt: time.Now().UTC().Format(time.RFC3339)})
	}
	store := &memoryPlaybackHistoryStore{}
	server := &Server{configManager: &mockConfigManager{cfg: cfg}, streamTracker: NewStreamTracker(nil, store)}
	api := app.Group("/api")
	api.Post("/v1/player/games/playback", server.handleGamePlaybackReport)
	server.setupGamePlayers(api)
	api.Get("/game-library/now-playing", server.handleActiveGames)
	api.Get("/game-library/now-playing/artwork/:id", server.handleActiveGameArtwork)
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "NES"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "NES", "Fixture.nes"), []byte("example game"), 0600))
	var cover bytes.Buffer
	require.NoError(t, png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 4, 5))))
	require.NoError(t, os.WriteFile(filepath.Join(root, "NES", "Fixture.png"), cover.Bytes(), 0600))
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

	var xbox testAPIResponse[gamelibrary.Catalog]
	get("catalog?xbox_browse=1", "", 401)
	require.NoError(t, json.Unmarshal(get("catalog?xbox_browse=1", "one", 200), &xbox))
	require.Len(t, xbox.Data.Games, 1)
	require.Empty(t, xbox.Data.Games[0].Title)
	require.Equal(t, c.Data.Games[0].Files, xbox.Data.Games[0].Files)
	require.NoError(t, json.Unmarshal(get("catalog?xbox_browse=1&system=nes", "one", 200), &xbox))
	require.Equal(t, c.Data.Games[0].Title, xbox.Data.Games[0].Title)
	require.Equal(t, c.Data.Games[0].Art, xbox.Data.Games[0].Art)
	require.NoError(t, json.Unmarshal(get("catalog?xbox_browse=1&system=snes", "one", 200), &xbox))
	require.Empty(t, xbox.Data.Games)
	route := "files/" + c.Data.Games[0].Files[0].ID
	get(route, "", 401)
	get("files/unknown", "one", 404)
	require.Equal(t, "example game", string(get(route, "one", 200)))
	get("sync/controller/profile", "invalid", 401)

	dashboard := func(path string, status int) ([]byte, string) {
		req := httptest.NewRequest("GET", "/api/game-library/now-playing"+path, nil)
		res, err := app.Test(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, status, res.StatusCode)
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return data, res.Header.Get("Content-Type")
	}
	report := gamePlaybackReport{
		SessionID: "session", StartedAtMS: 1000, State: "playing", GameID: c.Data.Games[0].ID,
		Title: "Player title", System: "nes", ElapsedSeconds: 45,
	}
	post := func(token string, expected int) {
		data, err := json.Marshal(report)
		require.NoError(t, err)
		req := httptest.NewRequest("POST", "/api/v1/player/games/playback", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := app.Test(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, expected, res.StatusCode)
	}
	artworkPath := "/artwork/" + report.GameID
	dashboard(artworkPath, 404)
	post("invalid", 401)
	post("one", 204)
	post("one", 204) // A repeated heartbeat updates the same activity row.
	playback := server.streamTracker.GetHistory()
	require.Len(t, playback, 1)
	require.Equal(t, "Game", playback[0].Source)
	require.Equal(t, report.GameID, playback[0].GameID)
	require.Equal(t, "nes", playback[0].GameSystem)
	require.Equal(t, int64(45), playback[0].PlayedSeconds)
	require.True(t, playback[0].IsActive)
	require.Empty(t, server.streamTracker.GetActive(), "game activity must not create a video stream")
	require.False(t, server.streamTracker.hasPlayback(), "game activity must not count as video playback")
	history, err := server.games.Activity(nil)
	require.NoError(t, err)
	require.Equal(t, int64(45), history[report.GameID].Seconds)
	list, _ := dashboard("", 200)
	var active testAPIResponse[[]activeGame]
	require.NoError(t, json.Unmarshal(list, &active))
	require.Len(t, active.Data, 1)
	require.Equal(t, "one", active.Data[0].PlayerID)
	require.Equal(t, "Fixture", active.Data[0].Title)
	require.Equal(t, "NES", active.Data[0].SystemLabel)
	require.Equal(t, report.GameID, active.Data[0].ArtworkID)
	require.GreaterOrEqual(t, active.Data[0].ElapsedSeconds, int64(45))
	imageBytes, contentType := dashboard(artworkPath, 200)
	require.Equal(t, "image/png", contentType)
	require.Equal(t, cover.Bytes(), imageBytes)
	dashboard("/artwork/"+c.Data.Games[0].Files[0].ID, 404)
	report.State = "stopped"
	post("one", 204)
	playback = server.streamTracker.GetHistory()
	require.Len(t, playback, 1)
	require.Equal(t, "Completed", playback[0].Status)
	require.Equal(t, int64(45), playback[0].PlayedSeconds)
	require.False(t, playback[0].IsActive)
	report.State = "playing"
	post("one", 204) // A delayed heartbeat cannot reopen a completed game.
	require.Equal(t, "Completed", server.streamTracker.GetHistory()[0].Status)
	history, err = server.games.Activity(nil)
	require.NoError(t, err)
	require.Equal(t, int64(45), history[report.GameID].Seconds)
	dashboard(artworkPath, 404)
	list, _ = dashboard("", 200)
	require.NoError(t, json.Unmarshal(list, &active))
	require.Empty(t, active.Data)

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

		if os.Getenv("TATER_EXTENDED_CONSOLES") == "1" {
			// Run the Retro-specific launch probes separately from the shared player suite.
			put := func(dir, name, body string) {
				dest := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0755))
				require.NoError(t, os.WriteFile(dest, []byte(body), 0600))
			}
			for _, name := range []string{
				"Commodore Amiga/Example/Game.adf",
				"CPC/Example/Game.dsk",
				"Atari 800/Example/Game.atr",
				"Atari ST/Example/Game.st",
				"Atari Jaguar/Example/Game.j64",
				"C64/Example/Game.d64",
				"NeoCD/Example/Game.chd",
				"Nintendo DS/Example/Game.nds",
				"TurboGrafx-CD/Example/Game.chd",
				"PC-FX/Example/Game.chd",
				"Saturn/Example/Game.chd",
				"PlayStation Portable/Example/Game.cso",
				"ZX Spectrum/Example/Game.tzx",
				"nintendo/superfamicom/Example/Game.smc",
				"nintendo/superfamicom/msu1/Example/Game.sfc",
				"3do/Example/track.bin", "Dreamcast/Example/track.bin",
			} {
				put(root, name, "game")
			}
			put(root, "nintendo/superfamicom/msu1/Example/Game.msu", "")
			put(root, "nintendo/superfamicom/msu1/Example/Game-1.pcm", "audio")
			put(root, "nintendo/superfamicom/msu1/Example/Other-1.pcm", "other")
			put(root, "3do/Example/Game.cue", "FILE \"track.bin\" BINARY\n")
			put(root, "Dreamcast/Example/Game.gdi", "1\n1 0 4 2352 track.bin 0\n")
			for _, name := range []string{"3DO/panafz10.bin", "PC Engine/syscard3.pce", "PC-FX/pcfx.rom", "Saturn/saturn_bios.bin", "Atari ST/tos.img", "NeoCD/neocd.bin", "DC/dc_boot.bin"} {
				put(bios, name, "firmware")
			}
			require.True(t, server.games.Start(server.gameDir(), &gamelibrary.Settings{Root: root, BIOS: bios}))
			require.Eventually(t, func() bool { return server.games.Dashboard().Games == 18 }, 3*time.Second, time.Millisecond)
			probe := exec.Command(binary, "extendedSystems")
			probe.Env = cmd.Env
			log, err := probe.CombinedOutput()
			t.Log(string(log))
			require.NoError(t, err)
		}
	}
	server.streamTracker.Stop()
	restored := NewStreamTracker(nil, store)
	require.NotEmpty(t, restored.GetHistory())
	require.Equal(t, int64(45), restored.GetHistory()[0].PlayedSeconds)
	restored.Stop()
	cfg.Players.Paired[0].RevokedAt = time.Now().Format(time.RFC3339)
	get(route, "one", 401)
}
