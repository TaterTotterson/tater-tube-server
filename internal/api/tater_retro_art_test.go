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
	app.Post("/tts", s.handleTaterPlayerCreateTTSRequest)
	app.Get("/candidates", s.handleTaterCoreCandidates)
	app.Post("/art", s.handleRetroPickArt)
	app.Post("/claim", s.handleRetroArtClaim)
	app.Post("/finish", s.handleRetroArtComplete)
	call := func(path, token string, payload any, status int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		if req.URL.Path == "/regular" || req.URL.Path == "/candidates" {
			req.Method = http.MethodGet
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, status, resp.StatusCode)
		if status != 200 && status != 201 {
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
	legacy := fiber.Map{"model": "local", "covers": true, "cover_ready": true, "edit": true}
	require.Nil(t, call("/claim", "worker", legacy, 200)["job"])
	legacy["cover_id"] = "in-flight"
	require.Equal(t, true, call("/claim", "worker", legacy, 200)["cancel_cover"])
	call("/claim", "worker", claim, 200)
	original := call("/regular", "paired", nil, 200)
	require.Len(t, original["items"], 2)
	require.NotContains(t, original, "game_picks")
	xboxBeforePicks := call("/regular?retro=1&xbox_systems=snes", "paired", nil, 200)
	require.Equal(t, true, xboxBeforePicks["tater_link"])
	require.Empty(t, xboxBeforePicks["game_picks"])
	require.Empty(t, call("/regular?retro=1&xbox_systems=n64", "paired", nil, 200)["game_picks"])
	require.Nil(t, call("/claim", "worker", claim, 200)["job"])
	call("/art", "paired", fiber.Map{"batch_id": "stale", "watch_ids": []string{"film"}, "game_ids": []string{"unknown"}}, 200)
	require.Nil(t, call("/claim", "worker", claim, 200)["job"])
	for range 2 {
		require.Equal(t, true, call("/art", "paired", request, 200)["pending"])
	}
	// A slow worker must reach the tail of the largest batch. A new batch
	// retires stale queued work, preserving the other list and a live render.
	profile := s.retroArt.profiles["household"]
	require.Len(t, profile.jobs, 3)
	for _, queued := range profile.jobs {
		require.True(t, queued.expires.After(now.Add(18*9*time.Minute)))
	}
	old := &retroArtJob{Title: "Old", Kind: "movie", key: "watch:old", expires: now.Add(time.Hour)}
	active := &retroArtJob{Title: "Active", Kind: "movie", ID: "active", key: "watch:active", retry: now.Add(time.Minute), expires: now.Add(time.Hour)}
	profile.jobs = append(profile.jobs, old, active)
	call("/art", "paired", fiber.Map{"batch_id": "batch", "watch_ids": []string{"film"}, "warm": true}, 200)
	require.Contains(t, profile.jobs, old)
	s.warmRetroBatch(ctx, "household", "core", []database.TaterRecommendation{
		{ID: "film", BatchID: "batch"}, {ID: "tv", BatchID: "batch"},
	}, nil)
	require.NotContains(t, profile.jobs, old)
	require.Contains(t, profile.jobs, active)
	require.Len(t, profile.jobs, 4)
	// A superseded render can finish, but a failed one should not return to the queue.
	call("/finish", "worker", fiber.Map{"id": "active", "png": ""}, 200)
	require.NotContains(t, profile.jobs, active)
	profile.jobs[0].expires = time.Now().Add(5 * time.Second)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 240, 124))))
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	for _, title := range []string{"Clock Tower", "Pixel Game", "Sea"} {
		job := call("/claim", "worker", claim, 200)["job"].(map[string]any)
		require.Equal(t, title, job["title"])
		require.True(t, profile.jobs[0].expires.After(time.Now().Add(9*time.Minute)))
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

	t.Run("stale players and retired jobs cannot bring old picks back", func(t *testing.T) {
		render := fiber.Map{"model": "new-style", "ready": true}
		call("/claim", "worker", render, 200)
		refresh := fiber.Map{"batch_id": "batch", "watch_ids": []string{"tv"}, "game_ids": []string{game}}
		require.Equal(t, true, call("/art", "paired", refresh, 200)["pending"])
		artProfile := s.retroArt.profiles["household"]
		require.Len(t, artProfile.jobs, 2)
		// Let the worker start a game while the old Watch title waits.
		artProfile.jobs[0].retry = time.Now().Add(time.Minute)
		running := call("/claim", "worker", render, 200)["job"].(map[string]any)
		require.Equal(t, "Pixel Game", running["title"])
		// An explicit empty game list replaces Play only. A missing list
		// was already tested by the Watch-only refresh above.
		clearGames := database.TaterRecommendationBatch{CoreID: "core", ProfileID: "household", GamePicksJSON: "[]", ExpiresAt: now.Add(time.Hour)}
		require.NoError(t, repo.SaveTaterRecommendations(ctx, clearGames, nil))
		s.warmRetroBatch(ctx, "household", "core", nil, []gamePick{})
		call("/finish", "worker", fiber.Map{"id": running["id"], "png": encoded}, 200)
		require.Len(t, artProfile.jobs, 1)
		require.Equal(t, "Sea", artProfile.jobs[0].Title)
		// A client with a stale game list must not queue an uncached image.
		call("/claim", "worker", fiber.Map{"model": "uncached"}, 200)
		call("/art", "paired", fiber.Map{"game_ids": []string{game}}, 200)
		require.Nil(t, call("/claim", "worker", fiber.Map{"model": "uncached", "ready": true}, 200)["job"])
	})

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
		picks := fiber.Map{"game_picks": []gamePick{{ID: "unknown"}, {ID: game, Reason: "An adventure like your favorite."}, {ID: game}},
			"boot_summary": "How about playing Pixel Game?"}
		result := call("/publish", "worker", picks, 200)
		require.Equal(t, float64(1), result["game_count"])
		require.Equal(t, "Pixel Game", call("/claim", "worker", render, 200)["job"].(map[string]any)["title"])
		require.Equal(t, mediaOnly, call("/regular", "paired", nil, 200))
		retro := call("/regular?retro=1", "paired", nil, 200)
		require.Len(t, retro["game_picks"], 1)
		require.Equal(t, "An adventure like your favorite.", retro["game_picks"].([]any)[0].(map[string]any)["reason"])
		xbox := call("/regular?retro=1&xbox_systems=snes", "paired", nil, 200)
		require.Len(t, xbox["game_picks"], 1)
		xboxPick := xbox["game_picks"].([]any)[0].(map[string]any)
		require.Equal(t, "An adventure like your favorite.", xboxPick["reason"])
		require.Equal(t, "Pixel Game", xboxPick["game"].(map[string]any)["title"])
		require.Equal(t, "batch", retro["batch"].(map[string]any)["id"])
		bootID, _ := retro["boot_batch_id"].(string)
		require.NotEmpty(t, bootID)
		require.NotEqual(t, "batch", bootID)
		voice := call("/tts", "paired", fiber.Map{"batch_id": bootID, "briefing_kind": "boot", "local_hour": 8}, 201)
		greeting, err := repo.GetTaterTTSRequest(ctx, voice["id"].(string), "retro")
		require.NoError(t, err)
		require.Equal(t, "Good morning. How about playing Pixel Game?", greeting.Text)

		// On cold start the worker recovers both lists and skips a dismissed movie.
		preload := fiber.Map{"model": "restart", "ready": true, "preload": true}
		for _, title := range []string{"Sea", "Pixel Game"} {
			require.Equal(t, title, call("/claim", "worker", preload, 200)["job"].(map[string]any)["title"])
		}
		yes := true
		_, err = s.games.Activity([]gamelibrary.Event{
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
		call("/publish", "worker", fiber.Map{"game_picks": []gamePick{}, "boot_summary": "Play Pixel Game again?"}, 200)
		replay := call("/regular?retro=1", "paired", nil, 200)
		require.Empty(t, replay["game_picks"])
		require.NotEqual(t, bootID, replay["boot_batch_id"])
		require.Equal(t, mediaOnly, call("/regular", "paired", nil, 200))
		_, err = s.games.Activity([]gamelibrary.Event{{Game: game, ID: "hide-emulator", Hidden: &yes}})
		require.NoError(t, err)
		require.Empty(t, call("/candidates?include_games=1", "worker", nil, 200)["game_history"])
		other, _ := s.gamePickCandidates("other")
		require.Empty(t, other)
	})

	t.Run("a newly published batch replaces queued artwork during player polling", func(t *testing.T) {
		render := fiber.Map{"model": "rotation", "preload": true}
		call("/claim", "worker", render, 200)
		profile := s.retroArt.profiles["household"]
		require.Len(t, profile.jobs, 1)
		require.Equal(t, "Sea", profile.jobs[0].Title)
		next := batch
		next.ID, next.GeneratedAt = "next", time.Now().UTC()
		rows := []database.TaterRecommendation{
			{ID: "new", BatchID: next.ID, Rank: 1, Title: "Moon", MediaType: "movie", CandidateID: "c", Source: "local_media", LaunchJSON: "{}", CreatedAt: next.GeneratedAt},
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for range 10 {
				s.retroArtwork(ctx, retroArtRequest{Batch: "batch", Watch: []string{"tv"}}, "")
			}
		}()
		require.NoError(t, repo.SaveTaterRecommendations(ctx, next, rows))
		s.warmRetroBatch(ctx, "household", "core", rows, nil)
		<-done
		render["ready"] = true
		require.Equal(t, "Moon", call("/claim", "worker", render, 200)["job"].(map[string]any)["title"])
		require.Nil(t, call("/claim", "worker", render, 200)["job"])
	})
	require.NoError(t, repo.RevokeTaterCore(ctx, "core", time.Now().UTC()))
	unlinked := call("/regular?retro=1&xbox_systems=snes", "paired", nil, 200)
	require.Equal(t, false, unlinked["tater_link"])
	require.Empty(t, unlinked["items"])
	require.Empty(t, unlinked["game_picks"])
	require.NotContains(t, unlinked, "batch")
}
