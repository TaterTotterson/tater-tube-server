package api

import (
	"bytes"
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
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestRetroUsesRegularLibraryArtwork(t *testing.T) {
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
	original := makePNG(60, 90)
	legacy := filepath.Join(dir, "Tater Pixel", "Film.png")
	require.NoError(t, os.Mkdir(filepath.Dir(legacy), 0755))
	require.NoError(t, os.WriteFile(legacy, makePNG(30, 45), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Film.mkv"), []byte("fixture"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Film.png"), original, 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Island", "poster.png"), original, 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(roms, "SNES", "RPG"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "SNES", "RPG", "Test.sfc"), []byte("fixture"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "SNES", "RPG", "Test.png"), original, 0644))
	movieID := taterVideoMediaID("films", 0, "movie", "Film.mkv")
	showID := taterVideoMediaID("shows", 0, "show", "Island")
	idx := taterLocalLibraryIndex{Schema: taterLocalLibraryIndexSchema, ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Videos: []taterLocalVideoIndex{
			{ID: movieID, CategoryID: "films", MediaType: "movie", Title: "Film", Path: "Film.mkv", HasArtwork: true, ArtworkRef: "Film.png"},
			{ID: showID, CategoryID: "shows", MediaType: "show", Title: "Island", Path: "Island", HasArtwork: true, ArtworkRef: "Island/poster.png"},
		}, Files: []taterLocalLibraryFileIndex{
			{CategoryID: "films", Path: "Film.mkv"}, {CategoryID: "shows", Path: "Island/S01E01.mkv"}, {CategoryID: "shows", Path: "Island/S01E02.mkv"},
		}}
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), idx))
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: roms}))
	require.Eventually(t, func() bool { return s.games.Dashboard().Games == 1 }, 2*time.Second, 5*time.Millisecond)
	games, _ := s.games.Snapshot()
	game := games.Catalog.Games[0]
	require.NotEmpty(t, game.Art)
	app := fiber.New()
	app.Get("/items", s.handleTaterUsenetItems)
	app.Get("/api/v1/player/artwork/local", s.handleTaterPlayerLocalArtwork)
	s.setupGamePlayers(app)
	request := func(url string, retro bool) []byte {
		t.Helper()
		req := httptest.NewRequest("GET", url, nil)
		req.Header.Set("Authorization", "Bearer player")
		if retro {
			req.Header.Set("X-Tater-Retro", "1")
		}
		resp, err := app.Test(req, 5000)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, 200, resp.StatusCode, string(body))
		return body
	}
	const catalog = "/v1/player/games/catalog"
	first := func(url string, retro bool) map[string]any {
		t.Helper()
		key := "items"
		if url == catalog {
			key = "games"
		}
		var envelope struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(request(url, retro), &envelope))
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(envelope.Data[key], &rows))
		require.NotEmpty(t, rows)
		return rows[0]
	}
	for _, url := range []string{"/items?category_id=local:films", "/items?category_id=local:shows"} {
		regular, retro := first(url, false), first(url, true)
		require.NotContains(t, retro, "pixelPoster")
		poster, _ := regular["poster"].(string)
		require.NotEmpty(t, poster, url)
		require.Equal(t, poster, retro["poster"])
		require.Equal(t, request(poster, false), request(poster+"&pixel=old", true))
	}
	require.FileExists(t, legacy)
	row := first(catalog, true)
	require.NotContains(t, row, "pixelArt")
	require.Equal(t, game.Art, row["art"])
	id, _, _ := strings.Cut(game.Art, "-")
	require.Equal(t, original, request("/v1/player/games/files/"+id, true))
}
