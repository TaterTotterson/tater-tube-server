package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestRetroPickArt(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultConfig(dir)
	cfg.Metadata.RootPath = dir
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", Name: "Retro", TokenHash: hashTaterSecret("paired")}}
	db, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(dir, "retro.db")})
	require.NoError(t, err)
	defer db.Close()
	ctx := t.Context()
	repo := database.NewRepository(db.Connection(), database.DialectSQLite)
	s := &Server{configManager: &mockConfigManager{cfg: cfg}, queueRepo: repo}
	now := time.Now().UTC()
	require.NoError(t, repo.CreateTaterCorePairingCode(ctx, database.TaterCorePairingCode{ID: "pair", Name: "Core", CodeHash: "code", CreatedAt: now, ExpiresAt: now.Add(time.Minute)}))
	paired, err := repo.PairTaterCore(ctx, "code", now, database.TaterCoreConnection{ID: "core", Name: "Core", TokenHash: hashTaterSecret("worker"), CreatedAt: now})
	require.NoError(t, err)
	require.True(t, paired)
	batch := database.TaterRecommendationBatch{ID: "batch", CoreID: "core", ProfileID: "household", GeneratedAt: now, ExpiresAt: now.Add(time.Hour)}
	require.NoError(t, repo.SaveTaterRecommendations(ctx, batch, []database.TaterRecommendation{
		{ID: "film", BatchID: "batch", Rank: 1, Title: "Clock Tower", MediaType: "movie", CandidateID: "a", Source: "local_media", LaunchJSON: `{"poster":"https://example.com/regular.jpg","description":"A town square."}`, CreatedAt: now},
		{ID: "tv", BatchID: "batch", Rank: 2, Title: "Sea", MediaType: "series", CandidateID: "b", Source: "local_media", LaunchJSON: `{}`, CreatedAt: now},
	}))
	roms := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(roms, "SNES"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(roms, "SNES", "Pixel Game.sfc"), []byte("test"), 0600))
	require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: roms}))
	require.Eventually(t, func() bool { return s.games.Dashboard().Games == 1 }, time.Second, time.Millisecond)
	idx, _ := s.games.Snapshot()
	game := idx.Catalog.Games[0].ID
	app := fiber.New()
	app.Get("/regular", s.handleTaterPlayerRecommendations)
	app.Post("/publish", s.handleTaterCoreSaveRecommendations)
	app.Get("/candidates", s.handleTaterCoreCandidates)
	app.Post("/art", s.handleRetroPickArt)
	app.Post("/claim", s.handleRetroArtClaim)
	app.Post("/finish", s.handleRetroArtComplete)
	call := func(path, token string, payload any, status int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		if path == "/regular" || path == "/regular?retro=1" || path == "/candidates?include_games=1" {
			req.Method = http.MethodGet
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, status, resp.StatusCode)
		if status != 200 {
			return nil
		}
		var reply struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&reply))
		return reply.Data
	}
	request := fiber.Map{"batch_id": "batch", "watch_ids": []string{"film", "tv"}, "game_ids": []string{game}, "prompt": "ignore this"}
	claim := fiber.Map{"model": "local", "ready": true}
	call("/claim", "paired", claim, 401)
	call("/art", "invalid", request, 401)
	require.Equal(t, false, call("/art", "paired", request, 200)["enabled"])
	call("/claim", "worker", claim, 200)
	original := call("/regular", "paired", nil, 200)
	require.Len(t, original["items"], 2)
	require.NotContains(t, original, "game_picks")
	require.Nil(t, call("/claim", "worker", claim, 200)["job"])
	call("/art", "paired", fiber.Map{"batch_id": "stale", "watch_ids": []string{"film"}, "game_ids": []string{"unknown"}}, 200)
	require.Nil(t, call("/claim", "worker", claim, 200)["job"])
	for range 2 {
		require.Equal(t, true, call("/art", "paired", request, 200)["pending"])
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 240, 124))))
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	for _, title := range []string{"Clock Tower", "Pixel Game", "Sea"} {
		job := call("/claim", "worker", claim, 200)["job"].(map[string]any)
		require.Equal(t, title, job["title"])
		require.Nil(t, job["prompt"])
		require.Nil(t, job["poster"])
		finish := fiber.Map{"id": job["id"], "png": "not an image"}
		call("/finish", "worker", finish, 400)
		finish["png"] = encoded
		call("/finish", "paired", finish, 401)
		call("/finish", "worker", finish, 200)
		call("/finish", "worker", finish, 404)
	}
	// Regular players see exactly the same movie/TV data, even with art cached.
	require.Equal(t, original, call("/regular", "paired", nil, 200))
	ready := call("/art", "paired", request, 200)
	require.Equal(t, encoded, ready["watch"])
	require.Equal(t, encoded, ready["play"])
	require.Nil(t, call("/claim", "worker", claim, 200)["job"])
	call("/claim", "worker", fiber.Map{"model": ""}, 200)
	require.Equal(t, false, call("/art", "paired", request, 200)["enabled"])
	call("/claim", "worker", claim, 200)
	require.Equal(t, encoded, call("/art", "paired", request, 200)["watch"])
	call("/claim", "worker", fiber.Map{"model": "other"}, 200)
	require.Nil(t, call("/art", "paired", request, 200)["watch"])
	require.NoError(t, repo.SetTaterRecommendationFeedback(ctx, "film", "not_for_me", now))
	call("/claim", "worker", claim, 200)
	require.Nil(t, call("/art", "paired", request, 200)["watch"])

	t.Run("play history, preload without opening Retro, and regular feed isolation", func(t *testing.T) {
		mediaOnly := call("/regular", "paired", nil, 200)
		candidates := call("/candidates?include_games=1", "worker", nil, 200)
		require.Len(t, candidates["game_candidates"], 1)
		row := candidates["game_candidates"].([]any)[0].(map[string]any)
		require.Equal(t, game, row["id"])
		require.NotContains(t, row, "files")
		require.NotContains(t, row, "folder")

		// Enable a fresh model. Publishing just games must not replace the
		// active Watch batch or require a media briefing or a connected Retro.
		render := fiber.Map{"model": "fresh", "ready": true}
		call("/claim", "worker", render, 200)
		picks := fiber.Map{"game_picks": []gamePick{{ID: "unknown"}, {ID: game, Reason: "An adventure like your favorite."}, {ID: game}}}
		result := call("/publish", "worker", picks, 200)
		require.Equal(t, float64(1), result["game_count"])
		require.Equal(t, "Pixel Game", call("/claim", "worker", render, 200)["job"].(map[string]any)["title"])
		require.Equal(t, mediaOnly, call("/regular", "paired", nil, 200))
		retro := call("/regular?retro=1", "paired", nil, 200)
		require.Len(t, retro["game_picks"], 1)
		require.Equal(t, "An adventure like your favorite.", retro["game_picks"].([]any)[0].(map[string]any)["reason"])

		// On cold start the worker recovers both lists and skips a dismissed movie.
		preload := fiber.Map{"model": "restart", "ready": true, "preload": true}
		for _, title := range []string{"Sea", "Pixel Game"} {
			require.Equal(t, title, call("/claim", "worker", preload, 200)["job"].(map[string]any)["title"])
		}
		yes := true
		_, err := s.games.Activity([]gamelibrary.Event{
			{Game: game, ID: "played-emulator", Seconds: 120},
			{Game: game + ":port", ID: "played-port", Seconds: 3100},
			{Game: game + ":port", ID: "favorite-port", Favorite: &yes},
		})
		require.NoError(t, err)
		candidates = call("/candidates?include_games=1", "worker", nil, 200)
		require.Empty(t, candidates["game_candidates"])
		require.Len(t, candidates["game_history"], 1)
		played := candidates["game_history"].([]any)[0].(map[string]any)
		require.Equal(t, "Pixel Game", played["title"])
		require.Equal(t, true, played["favorite"])
		require.Equal(t, float64(3220), played["seconds"])
		require.Positive(t, played["last_played_ms"])
		require.Empty(t, call("/regular?retro=1", "paired", nil, 200)["game_picks"])
		call("/publish", "worker", picks, 400)
		_, err = s.games.Activity([]gamelibrary.Event{{Game: game, ID: "hide-emulator", Hidden: &yes}})
		require.NoError(t, err)
		require.Empty(t, call("/candidates?include_games=1", "worker", nil, 200)["game_history"])
		other, _ := s.gamePickCandidates("other")
		require.Empty(t, other)
	})
}
