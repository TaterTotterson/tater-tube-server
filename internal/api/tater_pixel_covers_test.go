package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestPixelCoverLibrary(t *testing.T) {
	dir, roms := t.TempDir(), t.TempDir()
	cfg := config.DefaultConfig(dir)
	cfg.Metadata.RootPath = dir
	enabled := true
	cfg.LocalMedia.Enabled = &enabled
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", Name: "Retro", TokenHash: hashTaterSecret("player")}}
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{
		{ID: "films", Name: "Films", LibraryType: "movies", Paths: []string{dir}},
		{ID: "shows", Name: "Shows", LibraryType: "tv", Paths: []string{dir}},
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "Island"), 0755))
	makePNG := func(w, h int) []byte {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
		return buf.Bytes()
	}
	original := makePNG(600, 900)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Film.png"), original, 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(roms, "SNES", "RPG"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "SNES", "RPG", "Test.sfc"), []byte("fixture"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "SNES", "RPG", "Test.png"), original, 0644))
	movieID := taterVideoMediaID("films", 0, "movie", "Film.mkv")
	showID := taterVideoMediaID("shows", 0, "show", "Island")
	idx := taterLocalLibraryIndex{Schema: taterLocalLibraryIndexSchema, ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Videos: []taterLocalVideoIndex{
			{ID: movieID, CategoryID: "films", MediaType: "movie", Title: "Film", Path: "Film.mkv", HasArtwork: true, ArtworkRef: "Film.png"},
			{ID: showID, CategoryID: "shows", MediaType: "show", Title: "Island", Path: "Island"},
		}, Files: []taterLocalLibraryFileIndex{
			{CategoryID: "films", Path: "Film.mkv"}, {CategoryID: "shows", Path: "Island/S01E01.mkv"}, {CategoryID: "shows", Path: "Island/S01E02.mkv"},
		}}
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), idx))
	db, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(dir, "test.db")})
	require.NoError(t, err)
	defer db.Close()
	repo := database.NewRepository(db.Connection(), database.DialectSQLite)
	s := &Server{configManager: &mockConfigManager{cfg: cfg}, queueRepo: repo, streamTracker: NewStreamTracker(nil)}
	defer s.streamTracker.Stop()
	now := time.Now().UTC()
	require.NoError(t, repo.CreateTaterCorePairingCode(t.Context(), database.TaterCorePairingCode{ID: "pair", Name: "Core", CodeHash: "code", CreatedAt: now, ExpiresAt: now.Add(time.Minute)}))
	paired, err := repo.PairTaterCore(t.Context(), "code", now, database.TaterCoreConnection{ID: "core", Name: "Core", TokenHash: hashTaterSecret("worker"), CreatedAt: now})
	require.NoError(t, err)
	require.True(t, paired)
	require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: roms}))
	require.Eventually(t, func() bool { return s.games.Dashboard().Games == 1 }, 2*time.Second, 5*time.Millisecond)
	games, _ := s.games.Snapshot()
	game := games.Catalog.Games[0]
	require.NotEmpty(t, game.Art)
	app := fiber.New()
	app.All("/settings", s.handlePixelSettings)
	app.Post("/claim", s.handleRetroArtClaim)
	app.Post("/finish", s.handleRetroArtComplete)
	app.Get("/items", s.handleTaterUsenetItems)
	app.Get("/api/v1/player/artwork/local", s.handleTaterPlayerLocalArtwork)
	s.setupGamePlayers(app)
	request := func(url string, payload fiber.Map, retro bool, code int) []byte {
		t.Helper()
		data, err := json.Marshal(payload)
		require.NoError(t, err)
		method := "GET"
		if payload != nil {
			method = "POST"
		}
		req := httptest.NewRequest(method, url, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		token := "player"
		if url == "/claim" || url == "/finish" {
			token = "worker"
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if retro {
			req.Header.Set("X-Tater-Retro", "1")
		}
		resp, err := app.Test(req, 5000)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, code, resp.StatusCode, string(body))
		return body
	}
	call := func(url string, payload fiber.Map, retro bool) map[string]any {
		t.Helper()
		var result struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(request(url, payload, retro, 200), &result))
		return result.Data
	}
	claim := fiber.Map{"model": "local", "covers": true, "cover_ready": true, "edit": false}
	next := func() map[string]any {
		job, _ := call("/claim", claim, false)["job"].(map[string]any)
		return job
	}
	finish := func(job map[string]any, code int) {
		request("/finish", fiber.Map{"id": job["id"], "cover": true, "png": base64.StdEncoding.EncodeToString(makePNG(256, 384))}, false, code)
	}
	const films = "/items?category_id=local:films"
	const catalog = "/v1/player/games/catalog"
	art := func(url string, retro bool) map[string]any {
		key := "items"
		if url == catalog {
			key = "games"
		}
		return call(url, nil, retro)[key].([]any)[0].(map[string]any)
	}
	require.Nil(t, next())
	require.False(t, call("/settings", nil, false)["enabled"].(bool))
	call("/settings", fiber.Map{"enabled": true}, false)
	require.Nil(t, call("/claim", fiber.Map{"model": "local", "ready": true}, false)["job"], "old Core")
	require.NotContains(t, art(films, true), "pixelPoster")
	require.NotEmpty(t, art(films, true)["poster"])
	require.Equal(t, game.Art, art(catalog, true)["art"])
	show := next()
	require.Equal(t, "show", show["kind"])
	require.Empty(t, show["reference"])
	require.Nil(t, next(), "only one worker lease at a time")
	finish(show, 200)
	require.Nil(t, next(), "existing references must wait for Edit")
	require.NotEmpty(t, art("/items?category_id=local:shows", true)["pixelPoster"])
	claim["edit"] = true
	movie := next()
	require.Equal(t, "movie", movie["kind"])
	require.NotEmpty(t, movie["reference"])
	require.NotContains(t, movie, "path")
	require.NotContains(t, movie, "root")
	reader := s.streamTracker.AddStream("Film", "Local", "Den", "127.0.0.1", "player", 10)
	require.True(t, call("/claim", fiber.Map{"model": "local", "covers": true, "cover_id": movie["id"]}, false)["cancel_cover"].(bool))
	finish(movie, 404)
	require.Nil(t, next())
	s.streamTracker.Remove(reader.ID)
	for n := 0; n < 2; n++ {
		job := next()
		require.NotEmpty(t, job["reference"])
		finish(job, 200)
	}
	require.Nil(t, next())
	regular := art(films, false)
	retro := art(films, true)
	require.NotContains(t, regular, "pixelPoster")
	require.Equal(t, regular["poster"], retro["poster"])
	pixel := retro["pixelPoster"].(string)
	require.Contains(t, pixel, "pixel=")
	require.True(t, bytes.HasPrefix(request(pixel, nil, false, 200), []byte("\x89PNG")))
	require.NotContains(t, art(catalog, false), "pixelArt")
	require.Equal(t, game.Art, art(catalog, true)["art"])
	gameArt := art(catalog, true)["pixelArt"].(string)
	require.True(t, strings.HasPrefix(gameArt, game.ID+"-"))
	require.True(t, bytes.HasPrefix(request("/v1/player/games/files/"+game.ID, nil, true, 200), []byte("\x89PNG")))
	require.FileExists(t, filepath.Join(roms, "SNES", "Tater Pixel", "RPG", pixelFilename("Test.sfc", game.ID, false)))
	require.FileExists(t, filepath.Join(dir, "Island", "Tater Pixel", pixelFilename("Island", showID, true)))
	s.pixelArt = pixelArtState{} // restart
	require.Nil(t, next())
	require.Equal(t, pixel, art(films, true)["pixelPoster"])
	for _, kind := range pixelKinds {
		call("/settings", fiber.Map{"regenerate": kind}, false)
		job := next()
		require.Equal(t, kind, job["kind"])
		if kind == "movie" {
			require.Equal(t, pixel, art(films, true)["pixelPoster"])
		}
		finish(job, 200)
		require.Nil(t, next())
	}
	require.NotEqual(t, pixel, art(films, true)["pixelPoster"])
	require.NotEqual(t, gameArt, art(catalog, true)["pixelArt"])
	call("/settings", fiber.Map{"regenerate": "all"}, false)
	stale := next()
	call("/settings", fiber.Map{"enabled": false}, false)
	finish(stale, 404)
	require.Nil(t, next())
	require.NotContains(t, art(films, true), "pixelPoster")
	require.NotContains(t, art(catalog, true), "pixelArt")
	call("/settings", fiber.Map{"enabled": true}, false)
	for n := 0; n < 3; n++ {
		finish(next(), 200)
	}
	require.Nil(t, next())
	untouched, err := os.ReadFile(filepath.Join(dir, "Film.png"))
	require.NoError(t, err)
	require.Equal(t, original, untouched)

	// A file that disappears after indexing must not leave players stuck
	// with a broken pixel URL or a stale ready count.
	gamePath := filepath.Join(roms, "SNES", "Tater Pixel", "RPG", pixelFilename("Test.sfc", game.ID, false))
	require.NoError(t, os.Remove(gamePath))
	request("/v1/player/games/files/"+game.ID, nil, true, 404)
	require.NotContains(t, art(catalog, true), "pixelArt")
	require.Equal(t, game.Art, art(catalog, true)["art"])
	recoverGame := next()
	require.Equal(t, "game", recoverGame["kind"])
	// A write failure after rendering keeps the original and reports the destination.
	require.NoError(t, os.Mkdir(gamePath, 0755))
	finish(recoverGame, 500)
	require.NotContains(t, art(catalog, true), "pixelArt")
	require.NoDirExists(t, filepath.Join(s.pixelArt.dir, "Tater Pixel"))
	status := call("/settings", nil, false)
	require.Contains(t, status["writeError"], "not writable")
	require.Contains(t, status["writeError"], filepath.Dir(gamePath))
	require.Zero(t, s.pixelArt.counts["game"].Ready)
	call("/settings", fiber.Map{"retry": true}, false)
	require.Nil(t, next(), "blocked before rendering")
	require.Contains(t, call("/settings", nil, false)["writeError"], "not writable")
	require.NoError(t, os.Remove(gamePath))
	call("/settings", fiber.Map{"retry": true}, false)
	finish(next(), 200)
	require.Empty(t, call("/settings", nil, false)["writeError"])
	require.FileExists(t, gamePath)
	require.NotEmpty(t, art(catalog, true)["pixelArt"])
	require.False(t, s.pixelArt.records[s.pixelArt.items[game.ID].key].Cached)
	require.True(t, bytes.HasPrefix(request("/v1/player/games/files/"+game.ID, nil, true, 200), []byte("\x89PNG")))

	call("/settings", fiber.Map{"regenerate": "movie"}, false)
	failed := next()
	request("/finish", fiber.Map{"id": failed["id"], "cover": true, "png": ""}, false, 200)
	require.Nil(t, next())
	require.NotEmpty(t, art(films, true)["pixelPoster"])
	require.Equal(t, float64(1), call("/settings", nil, false)["failures"])
	request("/settings", fiber.Map{"regenerate": "oops"}, false, 400)
}

func TestPixelCoverSafeStorage(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "Tater Pixel")))
	require.Error(t, savePixelCover(root, "Tater Pixel/cover.png", "123", []byte("bad")))
	require.NoFileExists(t, filepath.Join(outside, "cover.png"))
	_, err := decodePixelCover("malformed")
	require.Error(t, err)
}
