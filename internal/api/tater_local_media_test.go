package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
)

func TestTaterLocalMovieItemsScansCleanMovieRows(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Big.Movie.2024.1080p")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(movieDir, "Big.Movie.2024.1080p.mkv"),
		filepath.Join(root, "Loose.Movie.1999.720p.mp4"),
		filepath.Join(root, "notes.txt"),
	} {
		if err := os.WriteFile(path, []byte("media"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	items, err := taterLocalMovieItems(nil, config.LocalMediaCategory{ID: "movies", Name: "Movies"}, []string{root}, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 movie rows, got %d: %#v", len(items), items)
	}

	if items[0].Title != "Big Movie" || items[0].MediaType != "movie" || items[0].SizeText != "MOVIE 2024" {
		t.Fatalf("unexpected first movie row: %#v", items[0])
	}
	if items[1].Title != "Loose Movie" || items[1].MediaType != "movie" || items[1].SizeText != "MOVIE 1999" {
		t.Fatalf("unexpected second movie row: %#v", items[1])
	}
	if !strings.Contains(items[0].StreamURL, "/api/tater/local/stream") || !strings.Contains(items[0].StreamURL, "player_token=token") {
		t.Fatalf("movie stream URL was not generated correctly: %s", items[0].StreamURL)
	}
}

func TestTaterLocalMovieItemsDefaultToClientSeek(t *testing.T) {
	root := t.TempDir()
	moviePath := filepath.Join(root, "Seek.Movie.2024.mkv")
	if err := os.WriteFile(moviePath, []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}

	enabled := true
	cfg := &config.Config{Transcoding: config.TranscodingConfig{Enabled: &enabled}}
	items, err := taterLocalMovieItems(cfg, config.LocalMediaCategory{ID: "movies", Name: "Movies"}, []string{root}, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].SeekMode != "client" {
		t.Fatalf("expected local movie catalog to default to client seek: %#v", items)
	}
}

func TestTaterLocalMovieItemsFallbackDoesNotProbeDurations(t *testing.T) {
	configDir := t.TempDir()
	moviePath := filepath.Join(configDir, "Fast.Browse.2026.mkv")
	if err := os.WriteFile(moviePath, []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}
	probeMarker := filepath.Join(configDir, "unexpected-probe")
	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, fmt.Sprintf(
		"#!/bin/sh\nprintf x >> %q\nprintf '92.000\\n'\n", probeMarker,
	))

	items, err := taterLocalMovieItems(cfg,
		config.LocalMediaCategory{ID: "movies", Name: "Movies"},
		[]string{configDir}, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].DurationSeconds != 0 {
		t.Fatalf("expected a fast durationless fallback row, got %#v", items)
	}
	if _, err := os.Stat(probeMarker); !os.IsNotExist(err) {
		t.Fatalf("fallback library browsing unexpectedly ran ffprobe: %v", err)
	}
}

func TestCleanMovieTitleAndYearTrimsOpenYearParen(t *testing.T) {
	title, year := cleanMovieTitleAndYear("Some Movie (2024)")

	if title != "Some Movie" || year != "2024" {
		t.Fatalf("expected clean title/year, got title=%q year=%q", title, year)
	}
}

func TestTaterAttachLocalPlayStatesAddsResumeFields(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	item := taterUsenetItem{
		Title:       "Resume Movie",
		Type:        "localFile",
		MediaType:   "movie",
		CategoryID:  "local:movies",
		SourceIndex: 0,
		Path:        "Resume.Movie.2024/Resume.Movie.2024.mkv",
	}
	taterSetLocalPlayStateIDs(&item)

	err := saveTaterPlayStateStore(cfg, taterPlayStateStore{Items: map[string]taterPlayState{
		item.PlayStateID: {
			ID:          item.PlayStateID,
			Title:       item.Title,
			MediaType:   item.MediaType,
			CategoryID:  item.CategoryID,
			SourceIndex: item.SourceIndex,
			Path:        item.Path,
			PositionMS:  90_000,
			DurationMS:  600_000,
			UpdatedAt:   time.Now().UTC(),
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	rows := taterAttachLocalPlayStates(cfg, []taterUsenetItem{item})
	if len(rows) != 1 || rows[0].ViewOffset != 90_000 || rows[0].ViewOffsetSec != 90 {
		t.Fatalf("expected resume fields on local row: %#v", rows)
	}
}

func TestTaterAttachLocalPlayStatesUsesLatestSeriesEpisode(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	first := taterUsenetItem{
		Title:       "S01E01 Pilot",
		Type:        "localFile",
		MediaType:   "episode",
		CategoryID:  "local:tv",
		SourceIndex: 0,
		Path:        "Some.Show.2020/Season 01/Some.Show.S01E01.mkv",
	}
	second := first
	second.Title = "S01E02 Next"
	second.Path = "Some.Show.2020/Season 01/Some.Show.S01E02.mkv"
	taterSetLocalPlayStateIDs(&first)
	taterSetLocalPlayStateIDs(&second)

	err := saveTaterPlayStateStore(cfg, taterPlayStateStore{Items: map[string]taterPlayState{
		first.SeriesStateID: {
			ID:          first.SeriesStateID,
			SeriesID:    first.SeriesStateID,
			Title:       second.Title,
			SeriesTitle: "Some Show",
			MediaType:   "episode",
			CategoryID:  second.CategoryID,
			SourceIndex: second.SourceIndex,
			Path:        second.Path,
			PositionMS:  120_000,
			DurationMS:  1_800_000,
			UpdatedAt:   time.Now().UTC(),
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	rows := taterAttachLocalPlayStates(cfg, []taterUsenetItem{first, second})
	if rows[0].ViewOffset != 0 {
		t.Fatalf("old episode should not inherit latest series resume state: %#v", rows[0])
	}
	if rows[1].ViewOffset != 120_000 || rows[1].SeriesStateID == "" {
		t.Fatalf("latest episode should get series resume state: %#v", rows[1])
	}
}

func TestTaterContinueWatchingUsesLocalMetadata(t *testing.T) {
	root := t.TempDir()
	movieDir := filepath.Join(root, "Moonrise.Manor.2024")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	moviePath := filepath.Join(movieDir, "Moonrise.Manor.2024.mkv")
	if err := os.WriteFile(moviePath, []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "movie.nfo"), []byte(
		`<movie><title>Moonrise Manor</title><year>2024</year><plot>A quiet mystery unfolds.</plot><mpaa>PG-13</mpaa><rating>7.8</rating><genre>Mystery</genre></movie>`), 0644); err != nil {
		t.Fatal(err)
	}

	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{root}, Enabled: boolPtr(true),
	}}
	relPath := "Moonrise.Manor.2024/Moonrise.Manor.2024.mkv"
	stateID := taterLocalPlayStateID("local:movies", 0, relPath)
	if err := saveTaterPlayStateStore(cfg, taterPlayStateStore{Items: map[string]taterPlayState{
		stateID: {
			ID: stateID, Title: "Moonrise Manor", MediaType: "movie", CategoryID: "local:movies",
			Path: relPath, PositionMS: 60_000, DurationMS: 600_000, UpdatedAt: time.Now().UTC(),
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rows, err := taterContinueWatchingItems(cfg, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Description != "A quiet mystery unfolds." || rows[0].Date != "2024" {
		t.Fatalf("expected local metadata on continue-watching item, got %#v", rows)
	}
	if rows[0].ContentRating != "PG-13" || rows[0].CommunityRating != 7.8 {
		t.Fatalf("expected content and community ratings, got %#v", rows[0])
	}
}

func TestTaterDiscoverPlayStateAppearsInContinueWatching(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.Players.Paired = []config.PlayerConfig{{
		ID: "discover-player", Name: "Discover Player", TokenHash: hashTaterSecret("discover-token"),
	}}

	server := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Post("/playstate", server.handleTaterPlayStateSave)
	body, err := json.Marshal(taterPlayState{
		ID:          "nzb:moonrise",
		Title:       "Moonrise Manor",
		MediaType:   "movie",
		Category:    "Movies",
		NzbURL:      "https://indexer.example/api?t=get&id=42&apikey=private-key",
		StreamIndex: 2,
		Poster:      "https://art.example/moonrise-poster.jpg",
		Backdrop:    "https://art.example/moonrise-backdrop.jpg",
		Description: "A quiet mystery unfolds.",
		Date:        "2026",
		PositionMS:  90_000,
		DurationMS:  600_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/playstate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer discover-token")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected Discover progress save to succeed, got %d", resp.StatusCode)
	}

	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	state, ok := store.Items["nzb:moonrise"]
	if !ok {
		t.Fatalf("expected Discover play state to be persisted: %#v", store.Items)
	}
	if strings.Contains(state.NzbURL, "private-key") || strings.Contains(state.NzbURL, "apikey") {
		t.Fatalf("Discover play state retained indexer authentication: %q", state.NzbURL)
	}
	if state.CategoryID != "discover" || state.Path != "" {
		t.Fatalf("Discover play state was treated as local media: %#v", state)
	}

	rows, err := taterContinueWatchingItems(cfg, "http://server", "current-player-token")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected one Discover Continue Watching row, got %#v", rows)
	}
	row := rows[0]
	if row.Type != "watchAgain" || row.PlayStateID != "nzb:moonrise" || row.StreamURL != "" {
		t.Fatalf("expected a re-preparable Discover row, got %#v", row)
	}
	if row.DiscoverIndex != 2 || row.ViewOffset != 90_000 || row.ProgressPercent != 15 {
		t.Fatalf("expected saved Discover stream and progress, got %#v", row)
	}
	if row.Poster != "https://art.example/moonrise-poster.jpg" || row.Description == "" {
		t.Fatalf("expected Discover artwork and metadata to survive, got %#v", row)
	}
}

func TestTaterPlayStateHeartbeatTracksPlayerUntilStopped(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.Players.Paired = []config.PlayerConfig{{
		ID: "living-room-player", Name: "Living Room", TokenHash: hashTaterSecret("player-token"),
	}}
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	server := &Server{
		configManager: &mockConfigManager{cfg: cfg},
		streamTracker: tracker,
	}
	app := fiber.New()
	app.Post("/playstate", server.handleTaterPlayStateSave)

	active := true
	state := taterPlayState{
		Title:          "Moonrise Manor",
		MediaType:      "movie",
		CategoryID:     "local:movies",
		Path:           "Moonrise Manor/Moonrise Manor.mkv",
		PositionMS:     30_000,
		DurationMS:     600_000,
		PlaybackActive: &active,
	}
	post := func(value taterPlayState) *http.Response {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/playstate", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer player-token")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	assert.Equal(t, http.StatusOK, post(state).StatusCode)
	streams := tracker.GetActive()
	assert.Len(t, streams, 1)
	assert.Equal(t, "living-room-player", streams[0].PlayerID)
	assert.Equal(t, "Living Room", streams[0].UserName)
	assert.NotEmpty(t, streams[0].MediaID)
	assert.Equal(t, "Moonrise Manor", streams[0].MediaTitle)
	assert.Equal(t, "movie", streams[0].MediaType)
	assert.Equal(t, "local:movies", streams[0].CategoryID)
	assert.Equal(t, "Moonrise Manor/Moonrise Manor.mkv", streams[0].MediaPath)
	assert.Equal(t, 30.0, streams[0].PlaybackPosition)
	assert.Equal(t, 600.0, streams[0].MediaDuration)

	// Reaching the completion threshold removes the item from Continue
	// Watching, but must not make an actively playing credits sequence vanish
	// from Active Streams.
	state.PositionMS = 590_000
	assert.Equal(t, http.StatusOK, post(state).StatusCode)
	assert.Len(t, tracker.GetActive(), 1)

	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, saved := range store.Items {
		assert.Nil(t, saved.PlaybackActive)
		assert.True(t, saved.Completed)
	}

	active = false
	state.PlaybackActive = &active
	streamCtx, cancelStream := context.WithCancel(context.Background())
	stream := tracker.AddStream("Moonrise Manor.mkv", "Local", "Living Room", "127.0.0.1", "test", 100)
	tracker.SetPlayerID(stream.ID, "living-room-player")
	tracker.SetCancelFunc(stream.ID, cancelStream)
	assert.Equal(t, http.StatusOK, post(state).StatusCode)
	assert.Empty(t, tracker.GetActive())
	select {
	case <-streamCtx.Done():
	default:
		t.Fatal("playback stop did not cancel the player's active server stream")
	}
}

func TestTaterPlayStateCompletedUsesCreditsThreshold(t *testing.T) {
	tests := []struct {
		name       string
		positionMS int64
		durationMS int64
		completed  bool
	}{
		{name: "movie before credits threshold", positionMS: 6_840_000, durationMS: 7_200_000},
		{name: "movie at five minute cap", positionMS: 6_900_000, durationMS: 7_200_000, completed: true},
		{name: "episode before five percent", positionMS: 1_709_000, durationMS: 1_800_000},
		{name: "episode at five percent", positionMS: 1_710_000, durationMS: 1_800_000, completed: true},
		{name: "short video before ten seconds", positionMS: 229_000, durationMS: 240_000},
		{name: "short video at ten seconds", positionMS: 230_000, durationMS: 240_000, completed: true},
		{name: "unknown duration", positionMS: 1_000, durationMS: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.completed, taterPlayStateCompleted(taterPlayState{
				PositionMS: test.positionMS,
				DurationMS: test.durationMS,
			}))
		})
	}
}

func TestTaterPlayStateClearRemovesSavedProgress(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.Players.Paired = []config.PlayerConfig{{
		ID: "local-player", Name: "Local Player", TokenHash: hashTaterSecret("clear-token"),
	}}
	relPath := "Moonrise Manor/Moonrise Manor.mkv"
	stateID := taterLocalPlayStateID("local:movies", 0, relPath)
	if err := saveTaterPlayStateStore(cfg, taterPlayStateStore{Items: map[string]taterPlayState{
		stateID: {
			ID: stateID, Title: "Moonrise Manor", MediaType: "movie", CategoryID: "local:movies",
			Path: relPath, PositionMS: 60_000, DurationMS: 600_000, UpdatedAt: time.Now().UTC(),
		},
	}}); err != nil {
		t.Fatal(err)
	}

	server := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Delete("/playstate", server.handleTaterPlayStateClear)
	body, err := json.Marshal(taterPlayState{
		ID: stateID, MediaType: "movie", CategoryID: "local:movies", Path: relPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/playstate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer clear-token")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected clear request to succeed, got %d", resp.StatusCode)
	}
	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := store.Items[stateID]; exists {
		t.Fatalf("expected play state %q to be removed", stateID)
	}
}

func TestTaterContinueDisplayStateAdvancesCompletedEpisode(t *testing.T) {
	root := t.TempDir()
	seasonDir := filepath.Join(root, "Some.Show.2020", "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"Some.Show.S01E01.Pilot.mkv",
		"Some.Show.S01E02.Next.mkv",
	} {
		if err := os.WriteFile(filepath.Join(seasonDir, name), []byte("media"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{LocalMedia: config.LocalMediaConfig{
		Enabled: boolPtr(true),
		Categories: []config.LocalMediaCategory{{
			ID:          "tv",
			Name:        "TV",
			LibraryType: "tv",
			Paths:       []string{root},
			Enabled:     boolPtr(true),
		}},
	}}
	state := taterPlayState{
		ID:          taterLocalSeriesStateID("local:tv", 0, "Some.Show.2020/Season 01/Some.Show.S01E01.Pilot.mkv"),
		SeriesID:    taterLocalSeriesStateID("local:tv", 0, "Some.Show.2020/Season 01/Some.Show.S01E01.Pilot.mkv"),
		Title:       "S01E01 Pilot",
		SeriesTitle: "Some Show",
		MediaType:   "episode",
		CategoryID:  "local:tv",
		SourceIndex: 0,
		Path:        "Some.Show.2020/Season 01/Some.Show.S01E01.Pilot.mkv",
		PositionMS:  1_790_000,
		DurationMS:  1_800_000,
		Completed:   true,
		UpdatedAt:   time.Now().UTC(),
	}

	next, ok := taterContinueDisplayState(cfg, state)
	if !ok {
		t.Fatal("expected completed episode to advance to next episode")
	}
	if !strings.Contains(next.Path, "S01E02") || next.PositionMS != 0 || next.Completed {
		t.Fatalf("expected next episode at start, got %#v", next)
	}
}

func TestTaterPlayStateNextReturnsStreamableEpisode(t *testing.T) {
	root := t.TempDir()
	seasonDir := filepath.Join(root, "Some.Show.2020", "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"Some.Show.S01E01.Pilot.mkv",
		"Some.Show.S01E02.Next.mkv",
	} {
		if err := os.WriteFile(filepath.Join(seasonDir, name), []byte("media"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{
		LocalMedia: config.LocalMediaConfig{
			Enabled: boolPtr(true),
			Categories: []config.LocalMediaCategory{{
				ID:          "tv",
				Name:        "TV",
				LibraryType: "tv",
				Paths:       []string{root},
				Enabled:     boolPtr(true),
			}},
		},
		Players: config.PlayersConfig{
			Paired: []config.PlayerConfig{{
				ID:        "local-player",
				Name:      "Local Player",
				TokenHash: hashTaterSecret("next-token"),
			}},
		},
	}
	manager := &mockConfigManager{cfg: cfg}
	server := &Server{configManager: manager}
	app := fiber.New()
	app.Post("/next", server.handleTaterPlayStateNext)

	body, err := json.Marshal(taterPlayState{
		Title:       "S01E01 Pilot",
		SeriesTitle: "Some Show",
		MediaType:   "episode",
		CategoryID:  "local:tv",
		SourceIndex: 0,
		Path:        "Some.Show.2020/Season 01/Some.Show.S01E01.Pilot.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/next", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer next-token")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected next episode request to succeed, got %d", resp.StatusCode)
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    struct {
			Item taterUsenetItem `json:"item"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Success || !strings.Contains(envelope.Data.Item.Path, "S01E02") {
		t.Fatalf("expected the second episode, got %#v", envelope)
	}
	if !strings.Contains(envelope.Data.Item.StreamURL, "/api/tater/local/stream") ||
		!strings.Contains(envelope.Data.Item.StreamURL, "player_token=next-token") {
		t.Fatalf("expected an authenticated next-episode stream URL, got %q", envelope.Data.Item.StreamURL)
	}
}

func TestTaterLocalTVItemsBrowsesShowsSeasonsEpisodes(t *testing.T) {
	root := t.TempDir()
	seasonDir := filepath.Join(root, "Some.Show.2020", "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, season := range []string{"Season 10", "Season 02", "Season 20", "Season 11"} {
		if err := os.MkdirAll(filepath.Join(root, "Some.Show.2020", season), 0755); err != nil {
			t.Fatal(err)
		}
	}
	episodePath := filepath.Join(seasonDir, "Some.Show.S01E02.The.One.1080p.mkv")
	if err := os.WriteFile(episodePath, []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}

	cat := config.LocalMediaCategory{ID: "tv", Name: "TV"}
	shows, err := taterLocalTVItems(nil, cat, []string{root}, "http://server", "token", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(shows) != 1 || shows[0].Title != "Some Show" || shows[0].MediaType != "show" {
		t.Fatalf("unexpected show rows: %#v", shows)
	}

	seasons, err := taterLocalTVItems(nil, cat, []string{root}, "http://server", "token", 0, "Some.Show.2020")
	if err != nil {
		t.Fatal(err)
	}
	expectedSeasons := []string{"Season 1", "Season 2", "Season 10", "Season 11", "Season 20"}
	if len(seasons) != len(expectedSeasons) {
		t.Fatalf("unexpected season rows: %#v", seasons)
	}
	for index, title := range expectedSeasons {
		if seasons[index].Title != title || seasons[index].MediaType != "season" {
			t.Fatalf("expected numeric season order %v, got %#v", expectedSeasons, seasons)
		}
	}

	episodes, err := taterLocalTVItems(nil, cat, []string{root}, "http://server", "token", 0, "Some.Show.2020/Season 01")
	if err != nil {
		t.Fatal(err)
	}
	if len(episodes) != 1 || episodes[0].Title != "S01E02 The One" || episodes[0].MediaType != "episode" {
		t.Fatalf("unexpected episode rows: %#v", episodes)
	}
}

func TestTaterLocalMovieItemsUsesFreshLibraryIndex(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{filepath.Join(configDir, "missing-movies")},
		Enabled:     boolPtr(true),
	}}
	cat := cfg.LocalMedia.Categories[0]
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Files: []taterLocalLibraryFileIndex{{
			CategoryID:      "movies",
			LibraryType:     "movies",
			SourceIndex:     0,
			Path:            "That Movie (2024)/That Movie (2024).mkv",
			Title:           "That Movie",
			Year:            "2024",
			SizeBytes:       1234,
			DurationSeconds: 92,
		}},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}

	items, err := taterLocalMovieItems(cfg, cat, taterLocalMediaCategoryPaths(cat), "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "That Movie" || items[0].MediaType != "movie" {
		t.Fatalf("unexpected indexed movie rows: %#v", items)
	}
	if !strings.Contains(items[0].StreamURL, "category_id=movies") || !strings.Contains(items[0].StreamURL, "player_token=token") {
		t.Fatalf("unexpected indexed movie stream URL: %q", items[0].StreamURL)
	}
	if items[0].DurationSeconds != 92 || items[0].DurationDisplay != "1:32" {
		t.Fatalf("expected indexed duration, got %#v", items[0])
	}
}

func TestTaterLocalMovieItemsDoesNotProbeMissingIndexedDuration(t *testing.T) {
	configDir := t.TempDir()
	probeMarker := filepath.Join(configDir, "unexpected-probe")
	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, fmt.Sprintf(
		"#!/bin/sh\nprintf x >> %q\nprintf '92.000\\n'\n", probeMarker,
	))
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{filepath.Join(configDir, "movies")},
		Enabled:     boolPtr(true),
	}}
	cat := cfg.LocalMedia.Categories[0]
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Files: []taterLocalLibraryFileIndex{{
			CategoryID:  "movies",
			LibraryType: "movies",
			SourceIndex: 0,
			Path:        "That Movie (2024).mkv",
			Title:       "That Movie",
		}},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}

	items, err := taterLocalMovieItems(cfg, cat, taterLocalMediaCategoryPaths(cat), "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].DurationSeconds != 0 {
		t.Fatalf("expected durationless indexed item, got %#v", items)
	}
	if _, err := os.Stat(probeMarker); !os.IsNotExist(err) {
		t.Fatalf("library browsing unexpectedly ran ffprobe: %v", err)
	}
}

func TestTaterLocalTVItemsUsesFreshLibraryIndex(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "tv",
		Name:        "TV",
		LibraryType: "tv",
		Paths:       []string{filepath.Join(configDir, "missing-tv")},
		Enabled:     boolPtr(true),
	}}
	cat := cfg.LocalMedia.Categories[0]
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Files: []taterLocalLibraryFileIndex{
			{
				CategoryID:      "tv",
				LibraryType:     "tv",
				SourceIndex:     0,
				Path:            "Some.Show.2020/Season 01/Some.Show.S01E01.Pilot.mkv",
				Title:           "Pilot",
				DurationSeconds: 1200,
			},
			{
				CategoryID:      "tv",
				LibraryType:     "tv",
				SourceIndex:     0,
				Path:            "Some.Show.2020/Season 01/Some.Show.S01E02.The.One.mkv",
				Title:           "The One",
				DurationSeconds: 1201,
			},
			{
				CategoryID:  "tv",
				LibraryType: "tv",
				SourceIndex: 0,
				Path:        "Some.Show.2020/Season 02/Some.Show.S02E01.Second.mkv",
				Title:       "Second",
			},
			{
				CategoryID:  "tv",
				LibraryType: "tv",
				SourceIndex: 0,
				Path:        "Some.Show.2020/Season 10/Some.Show.S10E01.Tenth.mkv",
				Title:       "Tenth",
			},
			{
				CategoryID:  "tv",
				LibraryType: "tv",
				SourceIndex: 0,
				Path:        "Some.Show.2020/Season 20/Some.Show.S20E01.Twentieth.mkv",
				Title:       "Twentieth",
			},
		},
		Videos: []taterLocalVideoIndex{{
			CategoryID: "tv", Path: "Some.Show.2020", MediaType: "show",
			Title: "Indexed Show", Description: "Saved series synopsis", Year: "2020",
			Genres: []string{"Science Fiction"}, Actors: []string{"Example Actor"}, TVDBID: 901,
		}},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}

	shows, err := taterLocalTVItems(cfg, cat, taterLocalMediaCategoryPaths(cat), "http://server", "token", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(shows) != 1 || shows[0].Title != "Some Show" || shows[0].MediaType != "show" {
		t.Fatalf("unexpected indexed show rows: %#v", shows)
	}
	if shows[0].SeasonCount != 4 || shows[0].EpisodeCount != 5 || shows[0].LeafCount != 5 {
		t.Fatalf("expected show counts on indexed row: %#v", shows[0])
	}

	discover, err := taterBuildLocalDiscoverLibrary(cfg, "http://server", "token", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(discover) != 1 || discover[0].Title != "Indexed Show" ||
		discover[0].Description != "Saved series synopsis" || discover[0].Category != "Science Fiction" ||
		discover[0].TVDBID != 901 || len(discover[0].Actors) != 1 {
		t.Fatalf("expected indexed show metadata while the media folder is offline, got %#v", discover)
	}

	seasons, err := taterLocalTVItems(cfg, cat, taterLocalMediaCategoryPaths(cat), "http://server", "token", -1, "Some.Show.2020")
	if err != nil {
		t.Fatal(err)
	}
	expectedIndexedSeasons := []string{"Season 1", "Season 2", "Season 10", "Season 20"}
	if len(seasons) != len(expectedIndexedSeasons) {
		t.Fatalf("unexpected indexed season rows: %#v", seasons)
	}
	for index, title := range expectedIndexedSeasons {
		if seasons[index].Title != title || seasons[index].MediaType != "season" {
			t.Fatalf("expected numeric indexed season order %v, got %#v", expectedIndexedSeasons, seasons)
		}
	}
	if seasons[0].EpisodeCount != 2 || seasons[0].LeafCount != 2 {
		t.Fatalf("expected episode count on season row: %#v", seasons[0])
	}

	episodes, err := taterLocalTVItems(cfg, cat, taterLocalMediaCategoryPaths(cat), "http://server", "token", -1, "Some.Show.2020/Season 01")
	if err != nil {
		t.Fatal(err)
	}
	if len(episodes) != 2 || episodes[0].Title != "S01E01 Pilot" || episodes[1].Title != "S01E02 The One" {
		t.Fatalf("unexpected indexed episode rows: %#v", episodes)
	}
	if !strings.Contains(episodes[0].StreamURL, "category_id=tv") || !strings.Contains(episodes[0].StreamURL, "source=0") {
		t.Fatalf("unexpected indexed episode stream URL: %q", episodes[0].StreamURL)
	}
}

func TestTaterAttachLocalFolderProgressAddsArtworkAndResumeItem(t *testing.T) {
	root := t.TempDir()
	showDir := filepath.Join(root, "Some.Show.2020")
	seasonDir := filepath.Join(showDir, "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(showDir, "poster.jpg"), []byte("poster"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(t.TempDir())
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "tv",
		Name:        "TV",
		LibraryType: "tv",
		Paths:       []string{root},
		Enabled:     boolPtr(true),
	}}
	episodePath := "Some.Show.2020/Season 01/Some.Show.S01E02.Next.mkv"
	seriesID := taterLocalSeriesStateID("local:tv", 0, episodePath)
	if err := saveTaterPlayStateStore(cfg, taterPlayStateStore{Items: map[string]taterPlayState{
		seriesID: {
			ID:          seriesID,
			SeriesID:    seriesID,
			Title:       "S01E02 Next",
			SeriesTitle: "Some Show",
			MediaType:   "episode",
			CategoryID:  "local:tv",
			SourceIndex: 0,
			Path:        episodePath,
			PositionMS:  300_000,
			DurationMS:  1_200_000,
			UpdatedAt:   time.Now().UTC(),
		},
	}}); err != nil {
		t.Fatal(err)
	}

	items := []taterUsenetItem{{
		Title:       "Some Show",
		Type:        "localFolder",
		MediaType:   "show",
		CategoryID:  "local:tv",
		SourceIndex: 0,
		Path:        "Some.Show.2020",
	}}
	decorateTaterPlayerHomeItems(cfg, "http://server", "player-token", items)
	items = taterAttachLocalFolderProgress(cfg, "http://server", "player-token", items)

	if !items[0].HasArtwork || !strings.Contains(items[0].Poster, "/api/v1/player/artwork/local") {
		t.Fatalf("expected show artwork: %#v", items[0])
	}
	if items[0].ResumeTitle != "S01E02 Next" || items[0].ResumeItem == nil {
		t.Fatalf("expected show resume context: %#v", items[0])
	}
	if items[0].ProgressPercent != 25 || items[0].ResumeItem.StreamURL == "" {
		t.Fatalf("expected playable 25%% resume item: %#v", items[0].ResumeItem)
	}
}

func TestTaterLocalMusicItemsBrowseAlbumsAndTracks(t *testing.T) {
	root := t.TempDir()
	albumDir := filepath.Join(root, "Cool.Artist", "Big.Album.2024")
	if err := os.MkdirAll(albumDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"01.Opening.Track.mp3",
		"02.Second.Track.flac",
		"cover.jpg",
	} {
		if err := os.WriteFile(filepath.Join(albumDir, name), []byte("audio"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{LocalMedia: config.LocalMediaConfig{
		Enabled: boolPtr(true),
		Categories: []config.LocalMediaCategory{{
			ID:          "music",
			Name:        "Music",
			LibraryType: "music",
			Paths:       []string{root},
			Enabled:     boolPtr(true),
		}},
	}}
	albums, err := taterLocalMusicAlbums(cfg, "http://server", "token", "music")
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 || albums[0].Title != "Big Album 2024" || albums[0].Artist != "Cool Artist" || albums[0].LeafCount != 2 {
		t.Fatalf("unexpected albums: %#v", albums)
	}

	tracks, err := taterLocalMusicTracks(cfg, "http://server", "token", albums[0].RatingKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %#v", tracks)
	}
	if tracks[0].Title != "Opening Track" || tracks[0].Index != 1 || tracks[0].Album != "Big Album 2024" {
		t.Fatalf("unexpected first track: %#v", tracks[0])
	}
	if !strings.Contains(tracks[0].StreamURL, "/api/tater/local/stream") || !strings.Contains(tracks[0].StreamURL, "player_token=token") {
		t.Fatalf("track stream URL was not generated correctly: %s", tracks[0].StreamURL)
	}
}

func TestTaterLocalMusicAlbumsUseBackgroundIndex(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		Metadata: config.MetadataConfig{RootPath: t.TempDir()},
		LocalMedia: config.LocalMediaConfig{
			Enabled: boolPtr(true),
			Categories: []config.LocalMediaCategory{{
				ID: "music", Name: "Music", LibraryType: "music",
				Paths: []string{root}, Enabled: boolPtr(true),
			}},
		},
	}
	albumID := taterMusicAlbumID("music", 0, "Artist/Album")
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		GeneratedAt:       time.Now(),
		Categories:        []taterLocalLibraryCategoryIndex{{ID: "music", LibraryType: "music"}},
		Albums: []taterLocalMusicAlbumIndex{{
			ID: albumID, CategoryID: "music", SourceIndex: 0,
			Path: "Artist/Album", Title: "Album", Artist: "Artist",
			TrackCount: 4, Genres: []string{"Jazz"}, HasArtwork: true,
		}},
		Files: []taterLocalLibraryFileIndex{{
			CategoryID: "music", LibraryType: "music", SourceIndex: 0,
			Path: "Artist/Album/01. First.flac", Title: "First", Artist: "Artist",
			Album: "Album", Track: 1, SizeBytes: 1234, DurationSeconds: 90,
		}},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}
	// The indexed album has no files in the root. A request-time directory walk
	// would return an empty list instead of the already scanned library.
	albums, err := taterLocalMusicAlbums(cfg, "http://server", "token", "music")
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 || albums[0].RatingKey != albumID || albums[0].LeafCount != 4 ||
		albums[0].Poster == "" || albums[0].Genre != "Jazz" {
		t.Fatalf("expected indexed album, got %#v", albums)
	}
	tracks, err := taterLocalMusicTracks(cfg, "http://server", "token", albumID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].Title != "First" || tracks[0].Index != 1 ||
		tracks[0].StreamURL == "" {
		t.Fatalf("expected indexed track, got %#v", tracks)
	}
}

func TestTaterLocalMusicAlbumsMergeIndexedGenresWithAndWithoutArtwork(t *testing.T) {
	root := t.TempDir()
	metadataRoot := t.TempDir()
	albumPaths := []string{
		filepath.Join("Bob Marley & The Wailers", "Exodus"),
		filepath.Join("Toots & The Maytals", "Funky Kingston"),
	}
	for _, albumPath := range albumPaths {
		dir := filepath.Join(root, albumPath)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "01 Track.flac"), []byte("audio"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	enabled := true
	cfg := &config.Config{
		Metadata: config.MetadataConfig{RootPath: metadataRoot},
		LocalMedia: config.LocalMediaConfig{
			Enabled: &enabled,
			Categories: []config.LocalMediaCategory{{
				ID:          "music",
				Name:        "Music",
				LibraryType: "music",
				Paths:       []string{root},
				Enabled:     &enabled,
			}},
		},
	}
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Albums: []taterLocalMusicAlbumIndex{
			{
				ID:         taterMusicAlbumID("music", 0, filepath.ToSlash(albumPaths[0])),
				CategoryID: "music",
				Genres:     []string{"Roots Reggae"},
			},
			{
				ID:             taterMusicAlbumID("music", 0, filepath.ToSlash(albumPaths[1])),
				CategoryID:     "music",
				Genres:         []string{"Ska"},
				HasArtwork:     true,
				ArtworkUpdated: 42,
			},
		},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}

	albums, err := taterLocalMusicAlbums(cfg, "http://server", "token", "music")
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 2 {
		t.Fatalf("expected two albums, got %#v", albums)
	}
	byTitle := map[string]taterUsenetItem{}
	for _, album := range albums {
		byTitle[album.Title] = album
	}
	exodus := byTitle["Exodus"]
	if strings.Join(exodus.Genres, "|") != "Roots Reggae|Reggae" || exodus.HasArtwork {
		t.Fatalf("genre-only indexed metadata was not merged: %#v", exodus)
	}
	funkyKingston := byTitle["Funky Kingston"]
	if strings.Join(funkyKingston.Genres, "|") != "Ska|Reggae" || !funkyKingston.HasArtwork {
		t.Fatalf("indexed genres and artwork were not merged: %#v", funkyKingston)
	}
	if !strings.Contains(funkyKingston.Poster, "/api/tater/music/artwork") {
		t.Fatalf("unexpected indexed artwork URL: %q", funkyKingston.Poster)
	}
}

func TestTaterLocalDiscoverRowsAndItems(t *testing.T) {
	movieRoot := t.TempDir()
	tvRoot := t.TempDir()
	horrorDir := filepath.Join(movieRoot, "Halloween.Horror.1978")
	metadataDir := filepath.Join(movieRoot, "Plain.File")
	cartoonDir := filepath.Join(tvRoot, "Looney.Tunes.1941", "Season 01")
	if err := os.MkdirAll(horrorDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(metadataDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cartoonDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(horrorDir, "Halloween.Horror.1978.mkv"), []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieRoot, "Funny.Comedy.1999.mp4"), []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metadataDir, "Plain.File.mkv"), []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metadataDir, "movie.nfo"), []byte(`<movie><title>Metadata Action</title><year>1988</year><genre>Action</genre><plot>From sidecar metadata.</plot></movie>`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cartoonDir, "Looney.Tunes.S1941E01.mkv"), []byte("media"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{LocalMedia: config.LocalMediaConfig{
		Enabled: boolPtr(true),
		Categories: []config.LocalMediaCategory{
			{
				ID:          "movies",
				Name:        "Movies",
				LibraryType: "movies",
				Paths:       []string{movieRoot},
				Enabled:     boolPtr(true),
			},
			{
				ID:          "tv",
				Name:        "TV",
				LibraryType: "tv",
				Paths:       []string{tvRoot},
				Enabled:     boolPtr(true),
			},
		},
	}}

	rows := taterLocalDiscoverRows(cfg)
	for _, title := range []string{"Movies", "Series", "Action", "Horror", "Comedy", "Animation & Cartoons", "1940s", "1970s", "1980s", "1990s"} {
		if !hasTaterLocalDiscoverTitle(rows, title) {
			t.Fatalf("expected discover row %q in %#v", title, rows)
		}
	}

	horrorItems, err := taterLocalDiscoverItems(cfg, "http://server", "token", "local-discover:genre:horror")
	if err != nil {
		t.Fatal(err)
	}
	if len(horrorItems) != 1 || horrorItems[0].Title != "Halloween Horror" || horrorItems[0].MediaType != "movie" {
		t.Fatalf("unexpected horror discover items: %#v", horrorItems)
	}
	if !strings.Contains(horrorItems[0].StreamURL, "/api/tater/local/stream") || !strings.Contains(horrorItems[0].StreamURL, "player_token=token") {
		t.Fatalf("local discovery item should include a playable stream URL: %s", horrorItems[0].StreamURL)
	}

	seriesItems, err := taterLocalDiscoverItems(cfg, "http://server", "token", "local-discover:series")
	if err != nil {
		t.Fatal(err)
	}
	if len(seriesItems) != 1 || seriesItems[0].Title != "Looney Tunes" || seriesItems[0].MediaType != "show" {
		t.Fatalf("unexpected series discover items: %#v", seriesItems)
	}

	decadeItems, err := taterLocalDiscoverItems(cfg, "http://server", "token", "local-discover:decade:1970")
	if err != nil {
		t.Fatal(err)
	}
	if len(decadeItems) != 1 || decadeItems[0].Title != "Halloween Horror" {
		t.Fatalf("unexpected 1970s discover items: %#v", decadeItems)
	}

	actionItems, err := taterLocalDiscoverItems(cfg, "http://server", "token", "local-discover:genre:action")
	if err != nil {
		t.Fatal(err)
	}
	if len(actionItems) != 1 || actionItems[0].Title != "Metadata Action" || actionItems[0].Date != "1988" || actionItems[0].Category != "Action" {
		t.Fatalf("expected NFO metadata to feed action discovery, got %#v", actionItems)
	}

	limitedMovies, err := taterLocalDiscoverItemsWithLimit(cfg, "http://server", "token", "local-discover:movies", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limitedMovies) != 1 {
		t.Fatalf("expected the requested discovery preview limit, got %d items", len(limitedMovies))
	}
	allMovies, err := taterLocalDiscoverItemsWithLimit(cfg, "http://server", "token", "local-discover:movies", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(allMovies) != 3 {
		t.Fatalf("expected the full discovery collection, got %d items", len(allMovies))
	}
}

func TestTaterRecentlyAddedGroupsLatestTVImportBatch(t *testing.T) {
	configDir := t.TempDir()
	tvRoot := filepath.Join(configDir, "tv")
	showPath := "Example Show (2024)"
	seasonPath := filepath.Join(showPath, "Season 01")
	if err := os.MkdirAll(filepath.Join(tvRoot, seasonPath), 0755); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "tv",
		Name:        "TV Shows",
		LibraryType: "tv",
		Paths:       []string{tvRoot},
		Enabled:     boolPtr(true),
	}}

	type episodeFixture struct {
		name      string
		addedUnix int64
	}
	episodes := []episodeFixture{
		{name: "Example.Show.S01E01.Pilot.mkv", addedUnix: 100},
		{name: "Example.Show.S01E02.Second.mkv", addedUnix: 200},
		{name: "Example.Show.S01E03.Third.mkv", addedUnix: 200},
	}
	files := make([]taterLocalLibraryFileIndex, 0, len(episodes))
	for _, episode := range episodes {
		relPath := filepath.ToSlash(filepath.Join(seasonPath, episode.name))
		files = append(files, taterLocalLibraryFileIndex{
			Key:              taterLocalLibraryFileKey("tv", 0, relPath),
			CategoryID:       "tv",
			LibraryType:      "tv",
			SourceIndex:      0,
			Path:             relPath,
			SizeBytes:        1024,
			ModifiedUnix:     episode.addedUnix,
			ModifiedUnixNano: episode.addedUnix * int64(time.Second),
			AddedUnix:        episode.addedUnix,
		})
	}
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		GeneratedAt:       time.Now().UTC(),
		Categories:        []taterLocalLibraryCategoryIndex{},
		Albums:            []taterLocalMusicAlbumIndex{},
		Videos:            []taterLocalVideoIndex{},
		Files:             files,
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}

	items, err := taterLocalDiscoverItems(
		cfg,
		"http://server",
		"player-token",
		"local-discover:recent",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one grouped show card, got %#v", items)
	}
	show := items[0]
	if show.Title != "Example Show" || show.MediaType != "show" {
		t.Fatalf("unexpected grouped show: %#v", show)
	}
	if show.Index != 200 || show.SizeText != "2 RECENT EPISODES" {
		t.Fatalf("unexpected recent batch metadata: %#v", show)
	}
	if len(show.RecentItems) != 2 {
		t.Fatalf("expected the two episodes from the latest import batch, got %#v", show.RecentItems)
	}
	if !strings.Contains(show.RecentItems[0].Path, "S01E02") ||
		!strings.Contains(show.RecentItems[1].Path, "S01E03") {
		t.Fatalf("expected the latest batch in episode order, got %#v", show.RecentItems)
	}
	for _, episode := range show.RecentItems {
		if !strings.Contains(episode.StreamURL, "player_token=player-token") {
			t.Fatalf("expected authenticated episode stream URL, got %q", episode.StreamURL)
		}
	}
}

func hasTaterLocalDiscoverTitle(rows []taterUsenetCategory, title string) bool {
	for _, row := range rows {
		if row.Title == title && row.Type == "localDiscover" {
			return true
		}
	}
	return false
}

func TestTaterTubeTVEnabledRequiresToggleAndLocalMedia(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "tv",
		Name:        "TV",
		LibraryType: "tv",
		Paths:       []string{t.TempDir()},
		Enabled:     boolPtr(true),
	}}

	if !taterTubeTVEnabled(cfg) {
		t.Fatal("expected Tube TV to be enabled when toggle and local media are configured")
	}

	cfg.TubeTV.Enabled = boolPtr(false)
	if taterTubeTVEnabled(cfg) {
		t.Fatal("expected Tube TV to be hidden when disabled")
	}

	cfg.TubeTV.Enabled = boolPtr(true)
	cfg.LocalMedia.Enabled = boolPtr(false)
	if taterTubeTVEnabled(cfg) {
		t.Fatal("expected Tube TV to be hidden without local media")
	}
}

func TestTaterTVCustomSourceSingleMovieFileDoesNotExpandLibrary(t *testing.T) {
	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	targetDir := filepath.Join(mediaRoot, "Target.Movie.2024")
	otherDir := filepath.Join(mediaRoot, "Other.Movie.2025")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherDir, 0755); err != nil {
		t.Fatal(err)
	}
	targetRel := "Target.Movie.2024/Target.Movie.2024.mkv"
	if err := os.WriteFile(filepath.Join(mediaRoot, filepath.FromSlash(targetRel)), []byte("target"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherDir, "Other.Movie.2025.mkv"), []byte("other"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}

	source := taterTVSource{Title: "Custom", Seen: map[string]bool{}}
	err := taterTVAddRefToSource(cfg, "http://server", "token", &source, config.TubeTVCustomSource{
		CategoryID:  "movies",
		SourceIndex: 0,
		Path:        targetRel,
		Title:       "Target Movie",
		MediaType:   "movie",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(source.Programs) != 1 {
		t.Fatalf("expected one selected movie, got %#v", source.Programs)
	}
	if source.Programs[0].Path != targetRel || source.Programs[0].Title != "Target Movie" {
		t.Fatalf("unexpected selected movie row: %#v", source.Programs[0])
	}
}

func TestTaterNzbWatchAgainRecordsLatestAndTrims(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Newznab.WatchAgainLimit = 2
	cfg.Newznab.WatchAgainRetentionDays = 30

	if err := taterRecordNzbWatchAgain(cfg, "First Movie", "https://indexer.example/api?t=get&id=1&apikey=secret", "Movies"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if err := taterRecordNzbWatchAgain(cfg, "Second Movie", "https://indexer.example/api?t=get&id=2&apikey=secret", "Movies"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if err := taterRecordNzbWatchAgain(cfg, "First Movie", "https://indexer.example/api?t=get&id=1&apikey=secret", "Movies"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if err := taterRecordNzbWatchAgain(cfg, "Third Movie", "https://indexer.example/api?t=get&id=3&apikey=secret", "Movies"); err != nil {
		t.Fatal(err)
	}

	rows, err := taterNzbWatchAgainRows(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected two watch again rows, got %#v", rows)
	}
	if rows[0].Title != "Third Movie" || rows[1].Title != "First Movie" {
		t.Fatalf("expected latest rows to be third then first, got %#v", rows)
	}
	if strings.Contains(rows[1].NzbURL, "secret") || strings.Contains(rows[1].NzbURL, "apikey") {
		t.Fatalf("watch again rows should not expose stored Newznab credentials: %s", rows[1].NzbURL)
	}
	if !strings.Contains(rows[1].SizeText, "2x") {
		t.Fatalf("expected repeat count in row detail, got %#v", rows[1])
	}
}

func TestTaterNzbWatchAgainPrunesExpiredRows(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Newznab.WatchAgainLimit = 50
	cfg.Newznab.WatchAgainRetentionDays = 1
	now := time.Now().UTC()

	if err := saveTaterNzbWatchAgainStoreUnlocked(cfg, taterNzbWatchAgainStore{Items: map[string]taterNzbWatchAgainEntry{
		"old": {
			ID:           "old",
			Title:        "Old Movie",
			NzbURL:       "https://indexer.example/api?t=get&id=old",
			LastPlayedAt: now.Add(-48 * time.Hour),
		},
		"new": {
			ID:           "new",
			Title:        "New Movie",
			NzbURL:       "https://indexer.example/api?t=get&id=new",
			LastPlayedAt: now,
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rows, err := taterNzbWatchAgainRows(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Title != "New Movie" {
		t.Fatalf("expected only unexpired row, got %#v", rows)
	}
}

func TestAttachTaterDurationAddsPlayerFields(t *testing.T) {
	item := taterUsenetItem{Title: "Track"}

	attachTaterDuration(&item, 65.4321)

	if item.Duration != 65 {
		t.Fatalf("expected rounded duration seconds, got %d", item.Duration)
	}
	if item.DurationSeconds != 65.432 {
		t.Fatalf("expected millisecond precision durationSeconds, got %f", item.DurationSeconds)
	}
	if item.DurationDisplay != "1:05" {
		t.Fatalf("expected display duration 1:05, got %q", item.DurationDisplay)
	}
}

func boolPtr(value bool) *bool {
	return &value
}

func fakeFFmpegWithProbe(t *testing.T, configDir string, probeScript string) string {
	t.Helper()
	binDir := filepath.Join(configDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	ffmpegPath := filepath.Join(binDir, "ffmpeg")
	ffprobePath := filepath.Join(binDir, "ffprobe")
	if err := os.WriteFile(ffmpegPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ffprobePath, []byte(probeScript), 0755); err != nil {
		t.Fatal(err)
	}
	return ffmpegPath
}

func TestEffectiveFFprobePathFindsTaterSibling(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	ffmpegPath := filepath.Join(binDir, "tater-ffmpeg")
	ffprobePath := filepath.Join(binDir, "tater-ffprobe")
	if err := os.WriteFile(ffmpegPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ffprobePath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	if got := effectiveFFprobePath(ffmpegPath); got != ffprobePath {
		t.Fatalf("expected sibling tater-ffprobe, got %q want %q", got, ffprobePath)
	}
}

func TestTaterBuildTVLineupUsesServerLocalMediaAndCommercials(t *testing.T) {
	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "media")
	episodeDir := filepath.Join(mediaRoot, "Looney.Tunes", "Season 1936")
	if err := os.MkdirAll(episodeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(episodeDir, "Looney.Tunes.S1936E01.mkv"), []byte("episode"), 0644); err != nil {
		t.Fatal(err)
	}

	commercialRoot := filepath.Join(configDir, "metadata", "tube-tv-commercials")
	commercialDir := filepath.Join(commercialRoot, "cartoon-network")
	if err := os.MkdirAll(commercialDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(commercialDir, "Snack.Ad.mp4"), []byte("ad"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '600.000\\n'\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "tv",
		Name:        "TV",
		LibraryType: "tv",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}
	cfg.TubeTV.AutoChannels = boolPtr(false)
	cfg.TubeTV.CommercialsEnabled = boolPtr(true)
	cfg.TubeTV.CustomChannels = []config.TubeTVCustomChannel{{
		ID:                 "cartoons",
		Title:              "Cartoons",
		CommercialCategory: "cartoon-network",
		Sources: []config.TubeTVCustomSource{{
			CategoryID:  "tv",
			SourceIndex: -1,
		}},
	}}

	channels, err := taterBuildTVLineup(cfg, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 1 {
		t.Fatalf("expected one custom channel, got %d: %#v", len(channels), channels)
	}
	if channels[0].Number != "02" || channels[0].Title != "Cartoons" {
		t.Fatalf("unexpected channel metadata: %#v", channels[0])
	}
	if !strings.Contains(channels[0].StreamURL, "/api/tater/tv/channel/02/playlist.m3u8") {
		t.Fatalf("expected channel HLS playlist URL, got %q", channels[0].StreamURL)
	}

	hasEpisode := false
	hasCommercial := false
	for _, row := range channels[0].Schedule {
		switch row["kind"] {
		case "episode":
			hasEpisode = strings.Contains(row["streamUrl"].(string), "/api/tater/local/stream")
		case "commercial":
			hasCommercial = strings.Contains(row["url"].(string), "/api/tater/tv/commercials/file")
		}
	}
	if !hasEpisode || !hasCommercial {
		t.Fatalf("expected episode and commercial schedule entries: %#v", channels[0].Schedule)
	}
}

func TestTaterTVCommercialCategoriesProbeDurations(t *testing.T) {
	configDir := t.TempDir()
	ffmpegPath := fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '12.500\\n11.000\\n'\n")

	commercialRoot := filepath.Join(configDir, "metadata", "tube-tv-commercials")
	commercialDir := filepath.Join(commercialRoot, "retro-ads")
	if err := os.MkdirAll(commercialDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(commercialDir, "Short Spot.mp4"), []byte("ad"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = ffmpegPath

	categories := taterTVCommercialCategories(cfg, "http://server", "token")
	if len(categories) != 1 || len(categories[0].Videos) != 1 {
		t.Fatalf("expected one probed commercial, got %#v", categories)
	}
	video := categories[0].Videos[0]
	if !video.DurationKnown {
		t.Fatalf("expected commercial duration to be known: %#v", video)
	}
	if video.Duration != 12.5 || video.FullDuration != 12.5 {
		t.Fatalf("expected probed commercial duration 12.5, got %#v", video)
	}
}

func TestTaterTVAutoChannelsRequireSelectedCommercialGroups(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(true)
	cfg.TubeTV.CommercialCategories = nil
	source := taterTVSource{
		Title:      "Auto Movies",
		SourceType: "auto",
	}
	for index := 0; index < 12; index++ {
		source.Programs = append(source.Programs, taterUsenetItem{
			Title:           fmt.Sprintf("Feature %d", index+1),
			StreamURL:       fmt.Sprintf("http://server/feature-%d", index+1),
			DurationSeconds: 600,
		})
	}
	commercials := []taterTVCommercialCategory{{
		ID: "ads",
		Videos: []taterTVCommercial{{
			Title:         "Ad",
			CategoryID:    "ads",
			Name:          "ad.mp4",
			Duration:      15,
			FullDuration:  15,
			DurationKnown: true,
		}},
	}}

	schedule, _ := taterTVBuildSchedule(cfg, source, commercials, rand.New(rand.NewSource(9)))
	brandBumpers := 0
	for _, row := range schedule {
		switch rowString(row, "kind") {
		case "commercial":
			t.Fatalf("auto channel scheduled an unselected commercial: %#v", row)
		case taterTVBrandBumperKind:
			brandBumpers++
		}
	}
	if brandBumpers == 0 {
		t.Fatal("expected Tater bumpers to remain enabled without commercial groups")
	}

	cfg.TubeTV.CommercialCategories = []string{"ads"}
	schedule, _ = taterTVBuildSchedule(cfg, source, commercials, rand.New(rand.NewSource(9)))
	hasCommercial := false
	for _, row := range schedule {
		if rowString(row, "kind") == "commercial" {
			hasCommercial = true
			break
		}
	}
	if !hasCommercial {
		t.Fatal("expected selected commercial group in auto-channel schedule")
	}
}

func TestTaterTVCustomChannelCanDisableCommercialsAndBumpers(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(true)
	cfg.TubeTV.CommercialCategories = []string{"ads"}
	cfg.TaterBumpers.LiveTV = boolPtr(true)
	source := taterTVSource{
		Title:               "Clean Channel",
		SourceType:          "custom",
		CommercialsDisabled: true,
		BumpersDisabled:     true,
		Programs: []taterUsenetItem{
			{Title: "Feature One", StreamURL: "http://server/feature-1", DurationSeconds: 600},
			{Title: "Feature Two", StreamURL: "http://server/feature-2", DurationSeconds: 600},
		},
	}
	commercials := []taterTVCommercialCategory{{
		ID: "ads",
		Videos: []taterTVCommercial{{
			Title: "Ad", CategoryID: "ads", Name: "ad.mp4", Duration: 15, DurationKnown: true,
		}},
	}}

	schedule, _ := taterTVBuildSchedule(cfg, source, commercials, rand.New(rand.NewSource(4)))
	if len(schedule) != len(source.Programs) {
		t.Fatalf("expected programming without break content, got %#v", schedule)
	}
	for _, row := range schedule {
		if kind := rowString(row, "kind"); kind != "movie" {
			t.Fatalf("expected only movies when commercials and bumpers are disabled, got %q: %#v", kind, row)
		}
	}
}

func TestTaterTVCustomChannelExhaustsEveryProgramBeforeRepeating(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(false)
	cfg.TaterBumpers.LiveTV = boolPtr(false)
	media := func(title, mediaType, path string) taterUsenetItem {
		return taterUsenetItem{
			Title: title, MediaType: mediaType, CategoryID: "local:library", SourceIndex: 0,
			Path: path, StreamURL: "http://server/" + path, DurationSeconds: 60,
		}
	}
	source := taterTVSource{
		Title: "Everything Once", SourceType: "custom",
		CommercialsDisabled: true, BumpersDisabled: true,
		Programs: []taterUsenetItem{
			media("Movie One", "movie", "movies/movie-1.mkv"),
			media("Movie Two", "movie", "movies/movie-2.mkv"),
		},
		Groups: []taterTVEpisodeGroup{
			{Title: "Show One", Episodes: []taterUsenetItem{
				media("Show One - Episode 1", "episode", "shows/one/s01e01.mkv"),
				media("Show One - Episode 2", "episode", "shows/one/s01e02.mkv"),
			}},
			{Title: "Show Two", Episodes: []taterUsenetItem{
				media("Show Two - Episode 1", "episode", "shows/two/s01e01.mkv"),
				media("Show Two - Episode 2", "episode", "shows/two/s01e02.mkv"),
				media("Show Two - Episode 3", "episode", "shows/two/s01e03.mkv"),
			}},
		},
	}
	poolSize := len(source.Programs) + len(source.Groups[0].Episodes) + len(source.Groups[1].Episodes)

	for seed := int64(0); seed < 25; seed++ {
		schedule, _ := taterTVBuildScheduleUntil(
			cfg, source, nil, rand.New(rand.NewSource(seed)), 0, float64(poolSize+1)*60,
		)
		keys := taterTVTestProgramKeys(schedule)
		if len(keys) != poolSize+1 {
			t.Fatalf("seed %d: expected one complete cycle and one repeated item, got %d: %#v", seed, len(keys), schedule)
		}
		seen := map[string]bool{}
		for _, key := range keys[:poolSize] {
			if seen[key] {
				t.Fatalf("seed %d: program %q repeated before the %d-item deck was exhausted: %#v", seed, key, poolSize, keys)
			}
			seen[key] = true
		}
		if !seen[keys[poolSize]] {
			t.Fatalf("seed %d: expected the next cycle to reuse the same program pool: %#v", seed, keys)
		}
		if keys[poolSize-1] == keys[poolSize] {
			t.Fatalf("seed %d: program repeated immediately across the cycle boundary: %#v", seed, keys)
		}
	}
}

func TestTaterTVCustomChannelRotationSurvivesGuideRefillAndJSONCache(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(false)
	cfg.TaterBumpers.LiveTV = boolPtr(false)
	source := taterTVSource{
		Title: "Persistent Rotation", SourceType: "custom",
		CommercialsDisabled: true, BumpersDisabled: true,
	}
	for index := 1; index <= 6; index++ {
		source.Programs = append(source.Programs, taterUsenetItem{
			Title:           fmt.Sprintf("Feature %d", index),
			MediaType:       "movie",
			CategoryID:      "local:movies",
			SourceIndex:     0,
			Path:            fmt.Sprintf("feature-%d.mkv", index),
			StreamURL:       fmt.Sprintf("http://server/feature-%d", index),
			DurationSeconds: 60,
		})
	}

	first, firstTotal := taterTVBuildScheduleUntilWithBumpersAndHistory(
		cfg, source, nil, nil, nil, rand.New(rand.NewSource(11)), 0, 2*60,
	)
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	var restored []map[string]any
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	second, _ := taterTVBuildScheduleUntilWithBumpersAndHistory(
		cfg, source, nil, nil, restored, rand.New(rand.NewSource(29)), firstTotal, 4*60,
	)

	keys := taterTVTestProgramKeys(append(restored, second...))
	if len(keys) != 4 {
		t.Fatalf("expected four programs across the initial guide and refill, got %#v", keys)
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			t.Fatalf("program %q repeated after guide cache restore before the deck was exhausted: %#v", key, keys)
		}
		seen[key] = true
	}
}

func taterTVTestProgramKeys(schedule []map[string]any) []string {
	keys := []string{}
	for _, row := range schedule {
		if taterTVIsInterstitial(rowString(row, "kind")) || rowFloat(row, "mediaOffset") > 0 {
			continue
		}
		if key := taterTVProgramRowKey(row); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

func TestTaterTVCustomChannelBumpersPlayWithoutCommercials(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(true)
	cfg.TaterBumpers.LiveTV = boolPtr(false)
	source := taterTVSource{
		Title:               "Bumper Only Channel",
		SourceType:          "custom",
		CommercialsDisabled: true,
		BumperGroups:        []string{"station-ids"},
		Programs: []taterUsenetItem{{
			Title: "Feature", StreamURL: "http://server/feature", DurationSeconds: 600,
		}},
	}
	bumperGroups := []taterTVBumperGroup{{
		ID:        "station-ids",
		Placement: taterTVBumperBefore,
		Videos: []taterTVBumper{{
			Title: "Station ID", GroupID: "station-ids", Name: "station.mp4",
			Placement: taterTVBumperBefore, Duration: 8, DurationKnown: true,
		}},
	}}
	decks := taterTVNewScheduleDecks(cfg, source, nil, bumperGroups)

	schedule, _ := taterTVBuildSchedulePassWithDecks(
		cfg, source, decks, rand.New(rand.NewSource(7)), 0, math.Inf(1),
	)
	if len(schedule) != 2 {
		t.Fatalf("expected a program followed by the selected bumper, got %#v", schedule)
	}
	if rowString(schedule[0], "kind") != "movie" || rowString(schedule[1], "kind") != "bumper" {
		t.Fatalf("expected bumper-only break without commercials, got %#v", schedule)
	}
}

func TestTaterTVBumpersWrapCommercialBreaksAndDoNotRepeatEarly(t *testing.T) {
	configDir := t.TempDir()
	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '8.000\\n'\n")

	files := map[string][]string{
		"before/network-ids": {"Before One.mp4", "Before Two.mp4", "Before Three.mp4"},
		"after/back-to-show": {"After One.mp4", "After Two.mp4"},
		"both/station-ids":   {"Both One.mp4", "Both Two.mp4"},
	}
	for relDir, names := range files {
		dir := filepath.Join(taterTVBumperRoot(cfg), relDir)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("bumper"), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}

	groups := taterTVBumperGroups(cfg, "http://server", "token")
	if len(groups) != 3 {
		t.Fatalf("expected three bumper groups, got %#v", groups)
	}
	before, after := taterTVBumperPools(groups, []string{"network-ids", "back-to-show", "station-ids"})
	if len(before) != 5 || len(after) != 4 {
		t.Fatalf("unexpected placement pools: before=%d after=%d", len(before), len(after))
	}

	rng := rand.New(rand.NewSource(12))
	deck := []taterTVBumper{}
	lastKey := ""
	seen := map[string]bool{}
	for i := 0; i < len(before); i++ {
		bumper, ok := taterTVNextBumper(before, &deck, &lastKey, rng)
		if !ok {
			t.Fatal("expected bumper from non-empty pool")
		}
		key := taterTVBumperKey(bumper)
		if seen[key] {
			t.Fatalf("bumper repeated before the deck was exhausted: %s", key)
		}
		seen[key] = true
	}

	cfg.TubeTV.CommercialsEnabled = boolPtr(true)
	source := taterTVSource{
		Title:        "Bumper Channel",
		BumperGroups: []string{"network-ids", "back-to-show", "station-ids"},
		Programs: []taterUsenetItem{{
			Title:           "Feature",
			StreamURL:       "http://server/feature",
			DurationSeconds: 600,
		}},
	}
	commercials := []taterTVCommercialCategory{{
		ID: "ads",
		Videos: []taterTVCommercial{{
			Title:         "Ad",
			CategoryID:    "ads",
			Name:          "ad.mp4",
			Duration:      15,
			FullDuration:  15,
			DurationKnown: true,
		}},
	}}
	schedule, _ := taterTVBuildSchedule(cfg, source, commercials, rand.New(rand.NewSource(3)))
	if len(schedule) < 5 {
		t.Fatalf("expected program, two bumpers, and commercials: %#v", schedule)
	}
	if rowString(schedule[0], "kind") != "movie" || rowString(schedule[1], "kind") != "bumper" {
		t.Fatalf("expected a bumper immediately before commercials: %#v", schedule)
	}
	if placement := rowString(schedule[1], "placement"); placement != "before" && placement != "both" {
		t.Fatalf("unexpected pre-commercial bumper placement %q", placement)
	}
	last := schedule[len(schedule)-1]
	if rowString(last, "kind") != "bumper" {
		t.Fatalf("expected a bumper after commercials: %#v", schedule)
	}
	if placement := rowString(last, "placement"); placement != "after" && placement != "both" {
		t.Fatalf("unexpected post-commercial bumper placement %q", placement)
	}
	taterBumperIndex := -1
	for index, row := range schedule {
		if rowString(row, "kind") == taterTVBrandBumperKind {
			taterBumperIndex = index
			break
		}
	}
	if taterBumperIndex < 3 || taterBumperIndex >= len(schedule)-1 {
		t.Fatalf("expected the Tater Tube bumper between commercials: %#v", schedule)
	}
	for _, row := range schedule[2:taterBumperIndex] {
		if rowString(row, "kind") != "commercial" {
			t.Fatalf("expected a commercial before the Tater Tube bumper: %#v", schedule)
		}
	}
	for _, row := range schedule[taterBumperIndex+1 : len(schedule)-1] {
		if rowString(row, "kind") != "commercial" {
			t.Fatalf("expected remaining commercials after the Tater Tube bumper: %#v", schedule)
		}
	}

	path, err := taterTVResolveSchedulePath(cfg, schedule[1])
	if err != nil {
		t.Fatalf("expected bumper schedule path to resolve: %v", err)
	}
	if filepath.Base(path) != rowString(schedule[1], "name") {
		t.Fatalf("resolved unexpected bumper path %q", path)
	}
	taterPath, err := taterTVResolveSchedulePath(cfg, schedule[taterBumperIndex])
	if err != nil {
		t.Fatalf("expected built-in Tater Tube bumper path to resolve: %v", err)
	}
	if filepath.Base(taterPath) != rowString(schedule[taterBumperIndex], "name") {
		t.Fatalf("resolved unexpected built-in bumper path %q", taterPath)
	}
}

func TestTaterTVBrandBumperMovesWithinCommercialBreak(t *testing.T) {
	seen := map[int]bool{}
	for seed := int64(0); seed < 100; seed++ {
		before := taterTVCommercialsBeforeBrandBumper(4, rand.New(rand.NewSource(seed)))
		if before < 1 || before > 4 {
			t.Fatalf("expected 1-4 commercials before the Tater bumper, got %d", before)
		}
		seen[before] = true
	}
	if len(seen) != 4 {
		t.Fatalf("expected the Tater bumper to use every valid position, got %#v", seen)
	}
}

func TestTaterTVBuiltInBumpersPlayWithoutCommercials(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(false)
	programs := make([]taterUsenetItem, 12)
	for index := range programs {
		programs[index] = taterUsenetItem{
			Title:           fmt.Sprintf("Feature %02d", index+1),
			StreamURL:       fmt.Sprintf("http://server/feature-%02d", index+1),
			DurationSeconds: 600,
		}
	}
	source := taterTVSource{
		Title:    "Tater Tube Channel",
		Programs: programs,
	}

	schedule, _ := taterTVBuildSchedule(cfg, source, nil, rand.New(rand.NewSource(9)))
	seen := map[string]bool{}
	programCount := 0
	programsSinceBumper := 0
	bumperCount := 0
	for _, row := range schedule {
		switch rowString(row, "kind") {
		case "movie":
			programCount++
			programsSinceBumper++
		case taterTVBrandBumperKind:
			if programsSinceBumper < 2 || programsSinceBumper > 4 {
				t.Fatalf("expected a built-in bumper after 2-4 programs, got %d: %#v", programsSinceBumper, schedule)
			}
			name := rowString(row, "name")
			if seen[name] {
				t.Fatalf("built-in bumper repeated before the deck was exhausted: %q", name)
			}
			seen[name] = true
			programsSinceBumper = 0
			bumperCount++
		default:
			t.Fatalf("unexpected clean-channel schedule entry: %#v", row)
		}
	}
	if programCount != len(programs) {
		t.Fatalf("expected all %d programs, got %d: %#v", len(programs), programCount, schedule)
	}
	if bumperCount < 3 || bumperCount > 6 {
		t.Fatalf("expected sparse built-in bumpers every 2-4 programs, got %d: %#v", bumperCount, schedule)
	}
	if programsSinceBumper >= 4 {
		t.Fatalf("expected the next bumper before four trailing programs, got %d: %#v", programsSinceBumper, schedule)
	}
}

func TestTaterTVBuiltInBumperDeckExhaustsEveryCycle(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	pool := taterTVBuiltInBumpers(cfg)
	if len(pool) != len(taterTVBrandBumperDefinitions) {
		t.Fatalf("expected all built-in bumpers, got %#v", pool)
	}

	rng := rand.New(rand.NewSource(21))
	deck := []taterTVBumper{}
	lastKey := ""
	previousKey := ""
	for cycle := 0; cycle < 3; cycle++ {
		seen := map[string]bool{}
		for range pool {
			bumper, ok := taterTVNextBumper(pool, &deck, &lastKey, rng)
			if !ok {
				t.Fatal("expected a built-in bumper")
			}
			key := taterTVBumperKey(bumper)
			if seen[key] {
				t.Fatalf("cycle %d repeated %q before exhausting the deck", cycle, key)
			}
			if previousKey != "" && key == previousKey {
				t.Fatalf("cycle %d repeated %q back-to-back", cycle, key)
			}
			seen[key] = true
			previousKey = key
		}
		if len(seen) != len(pool) {
			t.Fatalf("cycle %d did not play every bumper: %#v", cycle, seen)
		}
	}
}

func TestTaterTVBuiltInBumperCatalogHasUniqueCleanAssets(t *testing.T) {
	if len(taterTVBrandBumperDefinitions) != 16 {
		t.Fatalf("expected 16 unique built-in bumpers, got %d", len(taterTVBrandBumperDefinitions))
	}

	names := map[string]bool{}
	hashes := map[[sha256.Size]byte]string{}
	for _, definition := range taterTVBrandBumperDefinitions {
		if strings.Contains(strings.ToLower(definition.Name), "chip-x") {
			t.Fatalf("bumper name still contains Chip-X: %q", definition.Name)
		}
		if names[definition.Name] {
			t.Fatalf("duplicate bumper name %q", definition.Name)
		}
		names[definition.Name] = true
		if definition.Duration <= 0 {
			t.Fatalf("bumper %q has invalid duration %.3f", definition.Name, definition.Duration)
		}

		data, err := taterTVBrandBumperAssets.ReadFile("assets/tater-bumpers/" + definition.Name)
		if err != nil {
			t.Fatalf("bumper %q is missing from embedded assets: %v", definition.Name, err)
		}
		sum := sha256.Sum256(data)
		if duplicate, ok := hashes[sum]; ok {
			t.Fatalf("bumper %q duplicates %q", definition.Name, duplicate)
		}
		hashes[sum] = definition.Name
	}
}

func TestTaterTVUnknownDurationsAreNotScheduled(t *testing.T) {
	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	movieDir := filepath.Join(mediaRoot, "Unknown.Movie.2024")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "Unknown.Movie.2024.mkv"), []byte("not real media"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\necho probe failed >&2\nexit 1\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}
	cfg.TubeTV.AutoChannels = boolPtr(false)
	cfg.TubeTV.CustomChannels = []config.TubeTVCustomChannel{{
		ID:    "movie-channel",
		Title: "Movie Channel",
		Sources: []config.TubeTVCustomSource{{
			CategoryID:  "movies",
			SourceIndex: -1,
		}},
	}}

	channels, err := taterBuildTVLineup(cfg, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 0 {
		t.Fatalf("unknown-duration media should not create fallback Tube TV channels: %#v", channels)
	}
	if duration := taterTVDuration(taterUsenetItem{Title: "Unknown"}, "movie"); duration != 0 {
		t.Fatalf("movie fallback duration should be disabled, got %f", duration)
	}
	if duration := taterTVDuration(taterUsenetItem{Title: "Unknown"}, "episode"); duration != 0 {
		t.Fatalf("episode fallback duration should be disabled, got %f", duration)
	}
}

func TestTaterTVGuideBuildsAndExtendsSharedSchedule(t *testing.T) {
	taterTVResetGuide()
	defer taterTVResetGuide()

	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	movieDir := filepath.Join(mediaRoot, "Guide.Movie.2024")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "Guide.Movie.2024.mkv"), []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '7200.000\\n'\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}
	cfg.TubeTV.AutoChannels = boolPtr(false)
	cfg.TubeTV.CustomChannels = []config.TubeTVCustomChannel{{
		ID:    "movie-channel",
		Title: "Movie Channel",
		Sources: []config.TubeTVCustomSource{{
			CategoryID:  "movies",
			SourceIndex: -1,
		}},
	}}

	now := time.Now().Truncate(time.Second)
	guide, err := taterTVEnsureGuide(cfg, "http://server", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Channels) != 1 {
		t.Fatalf("expected one guide channel, got %#v", guide.Channels)
	}
	firstDuration := guide.Channels[0].TotalDuration
	if firstDuration < taterTVGuideHorizon.Seconds() {
		t.Fatalf("expected guide to plan at least %s, got %s", taterTVGuideHorizon, time.Duration(firstDuration*float64(time.Second)))
	}

	taterTVGuideMu.Lock()
	taterTVGuideCache.PlannedUntil = guide.StartedAt.Add(90 * time.Minute)
	taterTVGuideMu.Unlock()

	extended, err := taterTVEnsureGuide(cfg, "http://server", guide.StartedAt.Add(11*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if extended.StartedAt != guide.StartedAt {
		t.Fatalf("expected shared guide start to remain stable, got %s want %s", extended.StartedAt, guide.StartedAt)
	}
	if extended.Channels[0].TotalDuration <= firstDuration {
		t.Fatalf("expected guide extension beyond %f, got %f", firstDuration, extended.Channels[0].TotalDuration)
	}
}

func TestTaterTVBrowseGuideDoesNotWaitForRefresh(t *testing.T) {
	defer taterTVResetGuide()
	cfg := config.DefaultConfig(t.TempDir())
	now := time.Now()
	taterTVPublishGuide(taterTVGuideCacheEntry{
		Fingerprint:  taterTVGuideFingerprint(cfg),
		StartedAt:    now.Add(-time.Minute),
		PlannedUntil: now.Add(time.Hour),
		Channels:     []taterTVChannel{{Number: "01", Title: "Cached Channel"}},
	})

	taterTVGuideMu.Lock()
	type guideResult struct {
		entry taterTVGuideCacheEntry
		err   error
	}
	done := make(chan guideResult, 1)
	go func() {
		entry, err := taterTVBrowseGuide(cfg, "http://server", now)
		done <- guideResult{entry, err}
	}()
	var result guideResult
	select {
	case result = <-done:
		taterTVGuideMu.Unlock()
	case <-time.After(time.Second):
		taterTVGuideMu.Unlock()
		t.Fatal("browse request waited for the guide refresh lock")
	}
	if result.err != nil || len(result.entry.Channels) != 1 ||
		result.entry.Channels[0].Title != "Cached Channel" {
		t.Fatalf("expected cached channel during refresh, got %#v, %v", result.entry, result.err)
	}
	summary := taterTVPersonalizeChannelSummaries(result.entry.Channels, "http://server", "token")
	summary[0].Title = "Changed"
	again, err := taterTVBrowseGuide(cfg, "http://server", now)
	if err != nil || again.Channels[0].Title != "Cached Channel" {
		t.Fatalf("browse request changed cached guide: %#v, %v", again, err)
	}
}

func TestTaterTVBrowseGuideUsesDiskCacheDuringStartup(t *testing.T) {
	defer taterTVResetGuide()
	cfg := config.DefaultConfig(t.TempDir())
	now := time.Now()
	taterTVSaveGuideCache(cfg, taterTVGuideCacheEntry{
		Fingerprint:  taterTVGuideFingerprint(cfg),
		StartedAt:    now.Add(-time.Minute),
		PlannedUntil: now.Add(time.Hour),
		Channels:     []taterTVChannel{{Number: "02", Title: "Saved Channel"}},
	})
	taterTVGuideSnapshot.Store(nil)
	taterTVGuideMu.Lock()
	done := make(chan taterTVGuideCacheEntry, 1)
	go func() {
		guide, _ := taterTVBrowseGuide(cfg, "http://server", now)
		done <- guide
	}()
	select {
	case guide := <-done:
		taterTVGuideMu.Unlock()
		if len(guide.Channels) != 1 || guide.Channels[0].Title != "Saved Channel" {
			t.Fatalf("expected saved guide, got %#v", guide)
		}
	case <-time.After(time.Second):
		taterTVGuideMu.Unlock()
		t.Fatal("browse request waited for planner despite a saved guide")
	}
}

func TestTaterTVLibraryRefreshPreservesCurrentSchedule(t *testing.T) {
	taterTVResetGuide()
	cfg := config.DefaultConfig(t.TempDir())
	defer taterTVResetGuideForConfig(cfg)

	startedAt := time.Now().Add(-time.Hour).Truncate(time.Second)
	originalSchedule := []map[string]any{
		{"title": "Already On Air", "kind": "episode", "start": 0.0, "end": 3600.0},
		{"title": "Already Planned", "kind": "episode", "start": 3600.0, "end": 7200.0},
	}
	taterTVGuideCache = &taterTVGuideCacheEntry{
		Channels: []taterTVChannel{{
			Number: "03", Title: "Stable Channel", Schedule: originalSchedule, TotalDuration: 7200,
		}},
		StartedAt: startedAt, GeneratedAt: startedAt, UpdatedAt: startedAt,
		PlannedUntil: startedAt.Add(2 * time.Hour),
		Fingerprint:  taterTVGuideFingerprint(cfg),
	}

	now := time.Now().Truncate(time.Second)
	taterTVMarkGuideForLibraryRefresh(cfg, now)

	guide, ok := taterTVCachedGuide(cfg)
	if !ok {
		t.Fatal("expected the current guide to remain available during a library refresh")
	}
	if !guide.StartedAt.Equal(startedAt) {
		t.Fatalf("library refresh changed the live guide start: got %s want %s", guide.StartedAt, startedAt)
	}
	if !reflect.DeepEqual(guide.Channels[0].Schedule, originalSchedule) {
		t.Fatalf("library refresh replaced the current schedule: %#v", guide.Channels[0].Schedule)
	}
	if !guide.PlannedUntil.Equal(now) || !guide.UpdatedAt.IsZero() {
		t.Fatalf("expected only the planning horizon to expire, got planned=%s updated=%s", guide.PlannedUntil, guide.UpdatedAt)
	}
	if _, err := os.Stat(taterTVGuideCachePath(cfg)); err != nil {
		t.Fatalf("expected the preserved guide to remain durable: %v", err)
	}
}

func TestTaterTVGuideMaintenanceBackfillsDurationMissingFromOlderLibraryIndex(t *testing.T) {
	taterTVResetGuide()
	defer taterTVResetGuide()

	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	moviePath := filepath.Join(mediaRoot, "Indexed.Movie.2026.mkv")
	if err := os.MkdirAll(mediaRoot, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moviePath, []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '7200.000\\n'\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}

	info, err := os.Stat(moviePath)
	if err != nil {
		t.Fatal(err)
	}
	index := taterLocalLibraryIndex{
		Schema:            taterLocalLibraryIndexSchema,
		ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		GeneratedAt:       time.Now().UTC(),
		Files: []taterLocalLibraryFileIndex{{
			Key:              taterLocalLibraryFileKey("movies", 0, "Indexed.Movie.2026.mkv"),
			CategoryID:       "movies",
			LibraryType:      "movies",
			SourceIndex:      0,
			Path:             "Indexed.Movie.2026.mkv",
			SizeBytes:        info.Size(),
			ModifiedUnix:     info.ModTime().Unix(),
			ModifiedUnixNano: info.ModTime().UnixNano(),
		}},
	}
	if err := writeTaterJSON(taterLocalLibraryIndexPath(cfg), index); err != nil {
		t.Fatal(err)
	}
	if needed, reason := taterLocalLibraryIndexNeedsMaintenance(cfg); !needed || reason != "Backfilling video durations" {
		t.Fatalf("older index should need duration maintenance, needed=%v reason=%q", needed, reason)
	}
	if !beginTaterLocalLibraryScan(cfg, "Backfilling video durations") {
		t.Fatal("expected to start local library maintenance")
	}
	if _, err := runTaterLocalLibraryScan(cfg, taterLocalLibraryScanRequest{}); err != nil {
		t.Fatal(err)
	}
	if needed, reason := taterLocalLibraryIndexNeedsMaintenance(cfg); needed {
		t.Fatalf("maintained index should be ready for the guide: %s", reason)
	}

	channels, err := taterBuildTVLineup(cfg, "http://server", "token")
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) == 0 || channels[0].TotalDuration < taterTVGuideHorizon.Seconds() {
		t.Fatalf("expected indexed media to build a complete guide, got %#v", channels)
	}
}

func TestTaterTVGuideKeepsLastChannelsWhenRefreshFindsNoMedia(t *testing.T) {
	taterTVResetGuide()

	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	moviePath := filepath.Join(mediaRoot, "Reliable.Movie.2026.mkv")
	if err := os.MkdirAll(mediaRoot, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moviePath, []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '7200.000\\n'\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}
	defer taterTVResetGuideForConfig(cfg)

	now := time.Now().Truncate(time.Second)
	guide, err := taterTVEnsureGuide(cfg, "http://server", now)
	if err != nil || len(guide.Channels) == 0 {
		t.Fatalf("expected initial guide, got %#v error=%v", guide, err)
	}
	if err := os.RemoveAll(mediaRoot); err != nil {
		t.Fatal(err)
	}

	taterTVGuideMu.Lock()
	taterTVGuideCache.PlannedUntil = now.Add(time.Hour)
	taterTVGuideCache.UpdatedAt = now.Add(-taterTVGuideRetryInterval)
	taterTVGuideMu.Unlock()

	refreshed, err := taterTVEnsureGuide(cfg, "http://server", now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed.Channels) != len(guide.Channels) || refreshed.Channels[0].Title != guide.Channels[0].Title {
		t.Fatalf("expected last valid guide to survive an empty refresh, got %#v", refreshed.Channels)
	}
}

func TestTaterTVEmptyGuideRetriesOnPlannerInterval(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	entry := &taterTVGuideCacheEntry{
		Channels:     []taterTVChannel{},
		StartedAt:    now,
		UpdatedAt:    now,
		PlannedUntil: now,
	}
	if taterTVGuideNeedsRefresh(entry, now.Add(time.Minute)) {
		t.Fatal("empty guide should not be rebuilt for every player request")
	}
	if !taterTVGuideNeedsRefresh(entry, now.Add(taterTVGuideRetryInterval)) {
		t.Fatal("empty guide should be retried by the automatic planner")
	}
}

func TestTaterTVGuideRefreshesAfterServerClockCorrection(t *testing.T) {
	now := time.Date(2026, time.September, 6, 12, 0, 0, 0, time.UTC)
	entry := &taterTVGuideCacheEntry{
		Channels:     []taterTVChannel{{Title: "Future Channel"}},
		StartedAt:    now.Add(13 * time.Hour),
		UpdatedAt:    now,
		PlannedUntil: now.Add(25 * time.Hour),
	}
	if !taterTVGuideStartsInFuture(entry, now) {
		t.Fatal("a guide left in the future by a clock correction should be invalid")
	}
	if !taterTVGuideNeedsRefresh(entry, now) {
		t.Fatal("a future-dated guide should be rebuilt immediately")
	}

	entry.StartedAt = now.Add(30 * time.Second)
	if taterTVGuideStartsInFuture(entry, now) {
		t.Fatal("a small clock skew should not discard an otherwise valid guide")
	}
}

func TestTaterTVEnsureGuideReplacesFutureDatedCache(t *testing.T) {
	taterTVResetGuide()
	cfg := config.DefaultConfig(t.TempDir())
	defer taterTVResetGuideForConfig(cfg)

	now := time.Date(2026, time.September, 6, 12, 0, 0, 0, time.UTC)
	taterTVGuideCache = &taterTVGuideCacheEntry{
		Channels:     []taterTVChannel{{Title: "Future Channel"}},
		StartedAt:    now.Add(13 * time.Hour),
		GeneratedAt:  now.Add(13 * time.Hour),
		UpdatedAt:    now,
		PlannedUntil: now.Add(25 * time.Hour),
		Fingerprint:  taterTVGuideFingerprint(cfg),
	}

	guide, err := taterTVEnsureGuide(cfg, "http://server", now)
	if err != nil {
		t.Fatal(err)
	}
	if guide.StartedAt != now {
		t.Fatalf("expected rebuilt guide to start at %s, got %s", now, guide.StartedAt)
	}
	if len(guide.Channels) != 0 {
		t.Fatalf("expected invalid cached channels to be discarded, got %#v", guide.Channels)
	}
}

func TestTaterTVGuideCapsLargeSeriesWhileBuilding(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	episodes := make([]taterUsenetItem, 5000)
	for i := range episodes {
		episodes[i] = taterUsenetItem{
			Title:           fmt.Sprintf("Episode %04d", i+1),
			Path:            fmt.Sprintf("/series/season/episode-%04d.mkv", i+1),
			StreamURL:       fmt.Sprintf("http://server/episode/%04d", i+1),
			DurationSeconds: 10 * 60,
		}
	}
	source := taterTVSource{
		Title: "Large Series Channel",
		Groups: []taterTVEpisodeGroup{{
			Title:    "Large Series",
			Episodes: episodes,
		}},
	}

	schedule, total := taterTVBuildScheduleUntil(
		cfg,
		source,
		nil,
		rand.New(rand.NewSource(1)),
		0,
		taterTVGuideHorizon.Seconds(),
	)

	if total < taterTVGuideHorizon.Seconds() || total > taterTVGuideHorizon.Seconds()+10*60 {
		t.Fatalf("expected schedule to stop at the guide horizon, got %.0f seconds", total)
	}
	if len(schedule) > 145 {
		t.Fatalf("expected a bounded guide schedule, got %d rows", len(schedule))
	}
}

func TestTaterTVGuidePersistsAcrossMemoryReset(t *testing.T) {
	taterTVResetGuide()

	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	movieDir := filepath.Join(mediaRoot, "Saved.Guide.Movie.2024")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "Saved.Guide.Movie.2024.mkv"), []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.Transcoding.FFmpegPath = fakeFFmpegWithProbe(t, configDir, "#!/bin/sh\nprintf '7200.000\\n'\n")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}
	cfg.TubeTV.AutoChannels = boolPtr(false)
	cfg.TubeTV.CustomChannels = []config.TubeTVCustomChannel{{
		ID:    "movie-channel",
		Title: "Movie Channel",
		Sources: []config.TubeTVCustomSource{{
			CategoryID:  "movies",
			SourceIndex: -1,
		}},
	}}
	defer taterTVResetGuideForConfig(cfg)

	now := time.Now().Truncate(time.Second)
	guide, err := taterTVEnsureGuide(cfg, "http://server", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Channels) != 1 {
		t.Fatalf("expected one guide channel, got %#v", guide.Channels)
	}
	if _, err := os.Stat(taterTVGuideCachePath(cfg)); err != nil {
		t.Fatalf("expected guide cache file: %v", err)
	}

	if err := os.WriteFile(cfg.Transcoding.FFmpegPath, []byte("#!/bin/sh\necho should not probe >&2\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	taterTVResetGuide()

	loaded, err := taterTVEnsureGuide(cfg, "http://server", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.StartedAt != guide.StartedAt {
		t.Fatalf("expected persisted guide start %s, got %s", guide.StartedAt, loaded.StartedAt)
	}
	if len(loaded.Channels) != 1 || loaded.Channels[0].Title != "Movie Channel" {
		t.Fatalf("expected persisted channel, got %#v", loaded.Channels)
	}
	if loaded.Channels[0].TotalDuration != guide.Channels[0].TotalDuration {
		t.Fatalf("expected persisted duration %f, got %f", guide.Channels[0].TotalDuration, loaded.Channels[0].TotalDuration)
	}
}

func TestTaterTVPersonalizeChannelsRestoresScheduledItemURLs(t *testing.T) {
	channels := []taterTVChannel{{
		Number:   "02",
		Title:    "Cartoons",
		LogoPath: "tater-auto/cartoon-channel.png",
		Schedule: []map[string]any{
			{
				"title":       "Episode One",
				"kind":        "episode",
				"categoryId":  "local:tv",
				"sourceIndex": 0,
				"path":        "Show/Season 01/Episode One.mkv",
			},
			{
				"title":      "Snack Time",
				"kind":       "commercial",
				"categoryId": "retro-ads",
				"name":       "Snack Time.mp4",
			},
		},
	}}

	personalized := taterTVPersonalizeChannels(channels, "http://server:8080", "player token")
	if len(personalized) != 1 || len(personalized[0].Schedule) != 2 {
		t.Fatalf("unexpected personalized channels: %#v", personalized)
	}
	if !strings.Contains(personalized[0].StreamURL, "/api/tater/tv/channel/02/playlist.m3u8") {
		t.Fatalf("expected compatibility channel URL, got %q", personalized[0].StreamURL)
	}
	if !strings.Contains(personalized[0].LogoURL, "/api/v1/player/artwork/channel-logo") ||
		!strings.Contains(personalized[0].LogoURL, "number=02") ||
		!strings.Contains(personalized[0].LogoURL, "player_token=player+token") {
		t.Fatalf("expected personalized channel logo URL, got %q", personalized[0].LogoURL)
	}
	episodeURL := rowString(personalized[0].Schedule[0], "streamUrl")
	commercialURL := rowString(personalized[0].Schedule[1], "url")
	if !strings.Contains(episodeURL, "/api/tater/tv/channel/02/item/0") ||
		!strings.Contains(episodeURL, "player_token=player+token") {
		t.Fatalf("episode item URL was not restored: %q", episodeURL)
	}
	if !strings.Contains(commercialURL, "/api/tater/tv/channel/02/item/1") ||
		!strings.Contains(commercialURL, "player_token=player+token") {
		t.Fatalf("commercial item URL was not restored: %q", commercialURL)
	}
	if personalized[0].Schedule[0]["serverSeek"] != true ||
		rowString(personalized[0].Schedule[0], "seekMode") != "server" {
		t.Fatalf("scheduled server item should use server seek: %#v", personalized[0].Schedule[0])
	}
	if rowString(channels[0].Schedule[0], "streamUrl") != "" {
		t.Fatal("personalizing the guide mutated the cached schedule")
	}
}

func TestTaterTVPersonalizeChannelSummariesOmitSchedules(t *testing.T) {
	channels := []taterTVChannel{{
		Number: "02",
		Title:  "Cartoons",
		Schedule: []map[string]any{
			{
				"title": "Episode One",
				"kind":  "episode",
			},
		},
	}}

	personalized := taterTVPersonalizeChannelSummaries(channels, "http://server:8080", "player token")
	if len(personalized) != 1 {
		t.Fatalf("unexpected personalized channels: %#v", personalized)
	}
	if !strings.Contains(personalized[0].StreamURL, "/api/tater/tv/channel/02/playlist.m3u8") ||
		!strings.Contains(personalized[0].StreamURL, "player_token=player+token") {
		t.Fatalf("expected playable channel URL, got %q", personalized[0].StreamURL)
	}
	if len(personalized[0].Schedule) != 0 {
		t.Fatalf("expected summary schedule to be omitted, got %#v", personalized[0].Schedule)
	}
	if len(channels[0].Schedule) != 1 {
		t.Fatal("summarizing the guide mutated the cached schedule")
	}
}

func TestTaterTVPlayerGuideWindowKeepsCurrentBreakAndNextPrograms(t *testing.T) {
	startedAt := time.Date(2026, time.September, 9, 12, 0, 0, 0, time.UTC)
	channels := []taterTVChannel{{
		Number: "02",
		Title:  "Cartoons",
		Schedule: []map[string]any{
			{"title": "Already Aired", "kind": "movie", "start": 0.0, "end": 50.0},
			{"title": "Ad One", "kind": "commercial", "start": 50.0, "end": 60.0},
			{"title": "Tater", "kind": taterTVBrandBumperKind, "start": 60.0, "end": 70.0},
			{"title": "Ad Two", "kind": "commercial", "start": 70.0, "end": 80.0},
			{"title": "Program One", "kind": "movie", "start": 80.0, "end": 130.0},
			{"title": "Break Two", "kind": "commercial", "start": 130.0, "end": 140.0},
			{"title": "Program Two", "kind": "movie", "start": 140.0, "end": 190.0},
			{"title": "Program Three", "kind": "movie", "start": 190.0, "end": 240.0},
			{"title": "Program Four", "kind": "movie", "start": 240.0, "end": 290.0},
			{"title": "Program Five", "kind": "movie", "start": 290.0, "end": 340.0},
		},
	}}

	window := taterTVPlayerGuideWindow(channels, startedAt, startedAt.Add(65*time.Second))
	if len(window) != 1 {
		t.Fatalf("unexpected channel window: %#v", window)
	}
	schedule := window[0].Schedule
	if len(schedule) != 8 {
		t.Fatalf("expected current break and four programs, got %#v", schedule)
	}
	if rowString(schedule[0], "title") != "Ad One" {
		t.Fatalf("expected the complete current commercial break, got %#v", schedule)
	}
	if rowString(schedule[len(schedule)-1], "title") != "Program Four" {
		t.Fatalf("expected the fourth upcoming program last, got %#v", schedule)
	}
	if len(channels[0].Schedule) != 10 {
		t.Fatal("building a player guide window mutated the full server guide")
	}
}

func TestTaterTVChannelItemFromPath(t *testing.T) {
	number, index, ok := taterTVChannelItemFromPath("/api/tater/tv/channel/09/item/42")
	if !ok || number != "09" || index != 42 {
		t.Fatalf("unexpected parsed channel item: number=%q index=%d ok=%v", number, index, ok)
	}
	for _, path := range []string{
		"/api/tater/tv/channel/09/item",
		"/api/tater/tv/channel/09/item/nope",
		"/api/tater/tv/channel/09/item/-1",
		"/api/tater/tv/channel/09/playlist.m3u8",
	} {
		if _, _, ok := taterTVChannelItemFromPath(path); ok {
			t.Fatalf("malformed channel item path accepted: %s", path)
		}
	}
}

func TestTaterTVCurrentSchedulePositionWrapsElapsedTime(t *testing.T) {
	startedAt := time.Now().Add(-95 * time.Second)
	channel := taterTVChannel{
		Number:        "02",
		Title:         "Looping",
		TotalDuration: 90,
		Schedule: []map[string]any{
			{"title": "First", "duration": 60.0, "mediaOffset": 0.0, "start": 0.0, "end": 60.0},
			{"title": "Second", "duration": 30.0, "mediaOffset": 0.0, "start": 60.0, "end": 90.0},
		},
	}

	index, startOffset, remaining := taterTVCurrentSchedulePosition(channel, startedAt, startedAt.Add(95*time.Second))
	if index != 0 {
		t.Fatalf("expected wrapped schedule index 0, got %d", index)
	}
	if startOffset < 4.9 || startOffset > 5.1 {
		t.Fatalf("expected wrapped offset near 5 seconds, got %f", startOffset)
	}
	if remaining < 54.9 || remaining > 55.1 {
		t.Fatalf("expected wrapped remaining near 55 seconds, got %f", remaining)
	}
}

func TestTaterTVNumberSourcesHonorsReservedCustomChannels(t *testing.T) {
	numbered := taterTVNumberSources([]taterTVSource{{
		Title:         "The Phooey",
		SourceType:    "custom",
		ChannelNumber: "09",
	}})
	if len(numbered) != 1 || numbered[0].Number != "09" || numbered[0].Source.Title != "The Phooey" {
		t.Fatalf("expected lone custom channel to keep 09, got %#v", numbered)
	}

	sources := []taterTVSource{{Title: "Custom 09", SourceType: "custom", ChannelNumber: "09"}}
	for i := 1; i <= 8; i++ {
		sources = append(sources, taterTVSource{Title: fmt.Sprintf("Auto %d", i), SourceType: "auto"})
	}
	numbered = taterTVNumberSources(sources)
	if len(numbered) != 9 {
		t.Fatalf("expected 9 numbered sources, got %#v", numbered)
	}
	for i := 0; i < 7; i++ {
		wantNumber := fmt.Sprintf("%02d", i+2)
		wantTitle := fmt.Sprintf("Auto %d", i+1)
		if numbered[i].Number != wantNumber || numbered[i].Source.Title != wantTitle {
			t.Fatalf("slot %d = %#v, want %s/%s", i, numbered[i], wantNumber, wantTitle)
		}
	}
	if numbered[7].Number != "09" || numbered[7].Source.Title != "Custom 09" {
		t.Fatalf("expected reserved custom channel at 09, got %#v", numbered[7])
	}
	if numbered[8].Number != "10" || numbered[8].Source.Title != "Auto 8" {
		t.Fatalf("expected auto channels to continue at 10, got %#v", numbered[8])
	}

	numbered = taterTVNumberSources([]taterTVSource{
		{Title: "Regional One", SourceType: "custom", ChannelNumber: "01"},
		{Title: "Auto Two", SourceType: "auto"},
	})
	if len(numbered) != 2 {
		t.Fatalf("expected channel 01 plus an auto channel, got %#v", numbered)
	}
	if numbered[0].Number != "01" || numbered[0].Source.Title != "Regional One" {
		t.Fatalf("expected custom channel 01 first, got %#v", numbered[0])
	}
	if numbered[1].Number != "02" || numbered[1].Source.Title != "Auto Two" {
		t.Fatalf("expected auto numbering to continue at 02, got %#v", numbered[1])
	}
}

func TestTaterTVInterleaveAutoSourcesMixesMoviesAndSeries(t *testing.T) {
	movie := func(title string) taterTVSource {
		return taterTVSource{
			Title: title, SourceType: "auto_theme",
			Programs: []taterUsenetItem{{Title: title}},
		}
	}
	series := func(title string) taterTVSource {
		return taterTVSource{
			Title: title, SourceType: "auto_theme",
			Groups: []taterTVEpisodeGroup{{Title: title}},
		}
	}

	ordered := taterTVInterleaveAutoSources([]taterTVSource{
		{Title: "Custom 09", SourceType: "custom", ChannelNumber: "09"},
		movie("All Movies"), movie("Action Movies"), movie("Comedy Movies"),
		series("All Series"), series("Cartoon Channel"), series("Drama Channel"),
	})
	want := []string{
		"Custom 09", "All Movies", "All Series", "Action Movies",
		"Cartoon Channel", "Comedy Movies", "Drama Channel",
	}
	if len(ordered) != len(want) {
		t.Fatalf("interleaved source count = %d, want %d", len(ordered), len(want))
	}
	for i, title := range want {
		if ordered[i].Title != title {
			t.Fatalf("interleaved source %d = %q, want %q", i, ordered[i].Title, title)
		}
	}
	if ordered[0].ChannelNumber != "09" {
		t.Fatalf("custom channel number changed: %#v", ordered[0])
	}
}

func TestTaterTVInterleaveAutoSourcesPreservesSingleKindOrder(t *testing.T) {
	sources := []taterTVSource{
		{Title: "All Movies", SourceType: "auto", Programs: []taterUsenetItem{{Title: "One"}}},
		{Title: "Action Movies", SourceType: "auto_theme", Programs: []taterUsenetItem{{Title: "Two"}}},
	}
	ordered := taterTVInterleaveAutoSources(sources)
	if !reflect.DeepEqual(ordered, sources) {
		t.Fatalf("single-kind source order changed: %#v", ordered)
	}
}

func TestTaterTVStreamItemsStartAtLivePosition(t *testing.T) {
	configDir := t.TempDir()
	mediaRoot := filepath.Join(configDir, "movies")
	movieDir := filepath.Join(mediaRoot, "That Movie")
	if err := os.MkdirAll(movieDir, 0755); err != nil {
		t.Fatal(err)
	}
	moviePath := filepath.Join(movieDir, "That Movie's Cut.mkv")
	if err := os.WriteFile(moviePath, []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}
	commercialRoot := filepath.Join(configDir, "metadata", "tube-tv-commercials")
	commercialDir := filepath.Join(commercialRoot, "retro-ads")
	if err := os.MkdirAll(commercialDir, 0755); err != nil {
		t.Fatal(err)
	}
	commercialPath := filepath.Join(commercialDir, "Ad Spot.mp4")
	if err := os.WriteFile(commercialPath, []byte("ad"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultConfig(configDir)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID:          "movies",
		Name:        "Movies",
		LibraryType: "movies",
		Paths:       []string{mediaRoot},
		Enabled:     boolPtr(true),
	}}

	channel := taterTVChannel{
		Number:        "02",
		Title:         "Movies",
		TotalDuration: 150,
		Schedule: []map[string]any{
			{
				"title":        "That Movie",
				"kind":         "movie",
				"categoryId":   "local:movies",
				"sourceIndex":  0,
				"path":         "That Movie/That Movie's Cut.mkv",
				"duration":     120.0,
				"fullDuration": 120.0,
				"mediaOffset":  0.0,
				"start":        0.0,
				"end":          120.0,
			},
			{
				"title":        "Ad Spot",
				"kind":         "commercial",
				"categoryId":   "retro-ads",
				"name":         "Ad Spot.mp4",
				"duration":     30.0,
				"fullDuration": 30.0,
				"start":        120.0,
				"end":          150.0,
			},
		},
	}

	startedAt := time.Now().Add(-45 * time.Second)
	items, err := taterTVResolveStreamItems(cfg, channel, startedAt, time.Now(), 90)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected movie and commercial, got %#v", items)
	}
	if items[0].Path != moviePath {
		t.Fatalf("unexpected movie path %q", items[0].Path)
	}
	if items[0].StartSeconds < 44 || items[0].StartSeconds > 46 {
		t.Fatalf("expected live start near 45 seconds, got %f", items[0].StartSeconds)
	}
	if items[0].DurationSeconds < 74 || items[0].DurationSeconds > 76 {
		t.Fatalf("expected remaining movie duration near 75 seconds, got %f", items[0].DurationSeconds)
	}

	if items[1].Path != commercialPath {
		t.Fatalf("unexpected commercial path %q", items[1].Path)
	}
	if items[1].StartSeconds != 0 || items[1].DurationSeconds != 30 {
		t.Fatalf("expected full commercial segment, got %#v", items[1])
	}
}

func TestTaterTVItemTranscodeArgsMatchLocalPlayback(t *testing.T) {
	args := buildTaterTVChannelTranscodeArgs(config.TranscodingConfig{}, transcodeProfiles["crt_480p"], "none", "/media/movie.mkv", 12.5, 30, "", "")
	joined := strings.Join(args, " ")

	if strings.Contains(joined, "-f concat") {
		t.Fatalf("item transcode path must not use concat demuxer: %s", joined)
	}
	if strings.Contains(joined, "-re") || strings.Contains(joined, "initial_discontinuity") {
		t.Fatalf("item playback must not use continuous-channel pacing or discontinuities: %s", joined)
	}
	if !strings.Contains(joined, "-ss 12.500") || !strings.Contains(joined, "-t 30.000") {
		t.Fatalf("expected scheduled item start/duration in args: %s", joined)
	}
}

func TestTaterTVSegmentTranscodeArgsAddChannelLogoOverlay(t *testing.T) {
	args := buildTaterTVChannelTranscodeArgs(config.TranscodingConfig{}, transcodeProfiles["crt_480p"], "none", "/media/movie.mkv", 0, 30, "/metadata/logos/cartoon.png", "bottom_right")
	joined := strings.Join(args, " ")

	if !strings.Contains(joined, "-loop 1 -framerate 30 -i /metadata/logos/cartoon.png") {
		t.Fatalf("expected channel logo input in args: %s", joined)
	}
	if !strings.Contains(joined, "-filter_complex") || !strings.Contains(joined, "overlay=x=W-w-") {
		t.Fatalf("expected overlay filter in args: %s", joined)
	}
	if !strings.Contains(joined, "-map [vout] -map 0:a:0?") {
		t.Fatalf("expected generated video output mapping in args: %s", joined)
	}
	if strings.Contains(joined, " -vf ") {
		t.Fatalf("logo overlay path should use filter_complex instead of -vf: %s", joined)
	}
}

func TestTaterTVHLSArgsNormalizeAudioAndSegments(t *testing.T) {
	args := buildTaterTVChannelHLSArgs(
		config.TranscodingConfig{},
		transcodeProfiles["crt_480p"],
		"none",
		"/media/movie.mkv",
		12.5,
		30,
		"/metadata/logos/cartoon.png",
		"bottom_right",
		"/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.ts",
	)
	joined := strings.Join(args, " ")

	for _, expected := range []string{
		"-readrate 1",
		"-readrate_initial_burst 12",
		"-filter_complex",
		"overlay=x=W-w-",
		"-af aresample=async=1:first_pts=0",
		"pad=w=640:h=480:x=(ow-iw)/2:y=(oh-ih)/2:color=black,setsar=1",
		"-flags:v +cgop",
		"-g 60",
		"-bf 0",
		"-bsf:v dump_extra=freq=keyframe",
		"-color_primaries bt709",
		"-color_trc bt709",
		"-colorspace bt709",
		"-color_range tv",
		"-avoid_negative_ts disabled",
		"-muxdelay 0",
		"-muxpreload 0",
		"-f hls",
		"-hls_time 2",
		"-hls_segment_options mpegts_flags=+resend_headers+initial_discontinuity:mpegts_copyts=1",
		"-hls_flags independent_segments+temp_file",
		"-hls_segment_filename /tmp/hls/seg-%05d.ts",
		"/tmp/hls/index.m3u8",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("expected %q in HLS args: %s", expected, joined)
		}
	}
	if strings.Contains(joined, "-avoid_negative_ts make_zero") {
		t.Fatalf("HLS args must preserve the cross-item timestamp offset: %s", joined)
	}
	if strings.Contains(joined, "fps=") || strings.Contains(joined, " -r ") {
		t.Fatalf("HLS args must preserve each item's native frame cadence: %s", joined)
	}
}

func TestTaterTVHLSInitialPlaylistRequiresSixSegments(t *testing.T) {
	session := &taterTVHLSSession{}
	for range taterTVHLSInitialSegments - 1 {
		session.segments = append(session.segments, taterTVHLSSegment{Duration: 2})
	}
	if taterTVHLSInitialPlaylistReady(session) {
		t.Fatal("a live HLS playlist must not be served with fewer than six segments")
	}

	session.segments = append(session.segments, taterTVHLSSegment{Duration: 2})
	if !taterTVHLSInitialPlaylistReady(session) {
		t.Fatal("a six-segment live HLS window should be ready for Apple clients")
	}
}

func TestTaterTVHLSReusesPlayerSessionWithoutConsultingGuide(t *testing.T) {
	manager := &taterTVHLSManager{
		sessions:       map[string]*taterTVHLSSession{},
		playerSessions: map[string]string{},
	}
	session := &taterTVHLSSession{
		key: "stable-session", number: "03", accessed: time.Now(),
	}
	manager.sessions[session.key] = session
	manager.playerSessions["office-tv"] = session.key

	if got := manager.activeSessionForPlayer("office-tv", "03"); got != session {
		t.Fatalf("expected the player to retain its active channel session, got %#v", got)
	}
	if got := manager.activeSessionForPlayer("office-tv", "04"); got != nil {
		t.Fatalf("a different channel must not reuse the old encoder: %#v", got)
	}
	session.done = true
	if got := manager.activeSessionForPlayer("office-tv", "03"); got != nil {
		t.Fatalf("a completed channel session must not be reused: %#v", got)
	}
}

func TestTaterTVClientLogoOverlayUsesSeparateHLSSession(t *testing.T) {
	serverKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecH264, false, nil, 2, "", "")
	clientKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecH264, true, nil, 2, "", "")
	if serverKey == clientKey {
		t.Fatal("client-composited channel logos must not reuse a server-logo HLS session")
	}

	request := httptest.NewRequest(http.MethodGet,
		"http://server/api/tater/tv/channel/7/playlist.m3u8?tater_client_logo_overlay=1", nil)
	if !taterTVClientLogoOverlayRequested(request) {
		t.Fatal("expected client channel-logo overlay request to be detected")
	}

	session := taterTVHLSSession{
		number:            "7",
		publicID:          "guide",
		profileID:         "hdmi_4k",
		requestedAccel:    "qsv",
		preferredCodec:    transcodeCodecH264,
		audioChannels:     2,
		clientLogoOverlay: true,
	}
	segmentURL := session.segmentURI("item-00000/seg-00000.ts", "player-token")
	if !strings.Contains(segmentURL, "tater_client_logo_overlay=1") {
		t.Fatalf("client logo mode was not propagated to HLS segments: %s", segmentURL)
	}
}

func TestTaterTVHDRCapabilitiesUseSeparateHLSSessions(t *testing.T) {
	sdrKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecH264, true, nil, 2, "", "")
	hdrKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC, true, []string{"hlg", "hdr10"}, 2, "", "")
	reorderedHDRKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC, true, []string{"hdr10", "hlg"}, 2, "", "")
	if sdrKey == hdrKey {
		t.Fatal("HDR-capable Apple sessions must not reuse an SDR HLS session")
	}
	if hdrKey != reorderedHDRKey {
		t.Fatal("equivalent HDR capabilities should reuse the same HLS session")
	}
}

func TestTaterTVAudioLayoutsUseSeparateHLSSessions(t *testing.T) {
	stereoKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC, true, []string{"hdr10"}, 2, "", "")
	surroundKey := taterTVHLSKey("7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC, true, []string{"hdr10"}, 6, "", "")
	if stereoKey == surroundKey {
		t.Fatal("stereo and 5.1 clients must not reuse the same HLS session")
	}
}

func TestTaterTVFixedOutputsUseSeparateHLSSessions(t *testing.T) {
	hdr60 := taterTVHLSKey(
		"7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC,
		true, []string{"hdr10"}, 6, "hdr10", "60000/1001",
	)
	sdr60 := taterTVHLSKey(
		"7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC,
		true, []string{"hdr10"}, 6, "sdr", "60000/1001",
	)
	hdr30 := taterTVHLSKey(
		"7", "guide", "hdmi_4k", "qsv", transcodeCodecHEVC,
		true, []string{"hdr10"}, 6, "hdr10", "30000/1001",
	)
	if hdr60 == sdr60 || hdr60 == hdr30 || sdr60 == hdr30 {
		t.Fatal("fixed Tube TV range and cadence must be part of the HLS session identity")
	}

	session := taterTVHLSSession{
		number: "7", publicID: "guide", profileID: "hdmi_4k", requestedAccel: "qsv",
		preferredCodec: transcodeCodecHEVC, clientLogoOverlay: true,
		hdrFormats: []string{"hdr10"}, audioChannels: 6,
		outputVideoRange: "hdr10", outputFrameRate: "60000/1001",
	}
	segmentURL := session.segmentURI("item-00000/seg-00000.m4s", "player-token")
	if !strings.Contains(segmentURL, "tater_tv_output_range=hdr10") ||
		!strings.Contains(segmentURL, "tater_tv_output_fps=60000%2F1001") {
		t.Fatalf("fixed Tube TV output was not propagated to segments: %s", segmentURL)
	}
}

func TestTaterTVHLSArgsUseStableAAC51WhenRequested(t *testing.T) {
	args := buildTaterTVChannelHLSArgsWithTimelineRangeAndAudio(
		config.TranscodingConfig{}, transcodeProfiles["hdmi_4k"], "qsv", transcodeCodecHEVC,
		"/media/movie.mkv", 0, 30, 0, "", "", "/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.m4s", "hdr10", "hdr10", "", 2, 6, "",
	)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-map 0:a:2?") {
		t.Fatalf("expected selected main audio track in HLS output: %s", joined)
	}
	if !strings.Contains(joined, "-c:a aac -b:a 320k -ac 6 -ar 48000") {
		t.Fatalf("expected a stable AAC 5.1 HLS output: %s", joined)
	}
	if !strings.Contains(joined, "flags=spline") {
		t.Fatalf("expected Tube TV to use portable Spline scaling: %s", joined)
	}
	for _, aiFilter := range []string{"libplacebo", "custom_shader_path", "FSRCNNX", "ArtCNN"} {
		if strings.Contains(joined, aiFilter) {
			t.Fatalf("Tube TV must not use AI upscaling filter %q: %s", aiFilter, joined)
		}
	}
}

func TestTaterTVHLSArgsUseFixed4KHDR10AndCadence(t *testing.T) {
	args := buildTaterTVChannelHLSArgsWithTimelineRangeAndAudio(
		config.TranscodingConfig{}, transcodeProfiles["hdmi_4k"], "qsv", transcodeCodecHEVC,
		"/media/commercial.mp4", 0, 30, 0, "", "", "/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.m4s", "sdr", "hdr10", "sdr_to_hdr10_zscale", 0, 6,
		"60000/1001",
	)
	joined := strings.Join(args, " ")
	for _, expected := range []string{
		"zscale=pin=bt709",
		"p=bt2020:t=smpte2084",
		"pad=w=3840:h=2160",
		"fps=60000/1001",
		"-g 120",
		"-fps_mode cfr",
		"-profile:v main10",
		"-color_primaries bt2020",
		"-color_trc smpte2084",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("expected %q in fixed HDR10 HLS args: %s", expected, joined)
		}
	}
}

func TestTaterTVHLSArgsUseIndependentQSVSegments(t *testing.T) {
	args := buildTaterTVChannelHLSArgsWithCodec(
		config.TranscodingConfig{},
		transcodeProfiles["hdmi_1080p"],
		"qsv",
		transcodeCodecHEVC,
		"/media/movie.mkv",
		0,
		30,
		"",
		"",
		"/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.ts",
	)
	joined := strings.Join(args, " ")
	for _, expected := range []string{
		"-c:v hevc_qsv",
		"-forced_idr 1",
		"pad=w=1920:h=1080",
		"format=p010le",
		"-profile:v main10",
		"-tag:v hvc1",
		"-hls_segment_type fmp4",
		"-hls_fmp4_init_filename init.mp4",
		"-hls_segment_filename /tmp/hls/seg-%05d.m4s",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("expected %q in HLS args: %s", expected, joined)
		}
	}
	if strings.Contains(joined, "-hls_segment_type mpegts") {
		t.Fatalf("HEVC Tube TV must use Apple-compatible fragmented MP4: %s", joined)
	}
}

func TestTaterTVHLSArgsPreserveHDR10AsMain10(t *testing.T) {
	args := buildTaterTVChannelHLSArgsWithTimelineAndRange(
		config.TranscodingConfig{}, transcodeProfiles["hdmi_4k"], "qsv", transcodeCodecHEVC,
		"/media/movie.mkv", 0, 30, 0, "", "", "/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.m4s", "hdr10", "hdr10", "",
	)
	joined := strings.Join(args, " ")
	for _, expected := range []string{
		"-c:v hevc_qsv", "format=p010le", "-profile:v main10", "-pix_fmt p010le",
		"-color_primaries bt2020", "-color_trc smpte2084", "-colorspace bt2020nc",
		"-hls_segment_type fmp4",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("expected %q in HDR HLS args: %s", expected, joined)
		}
	}
}

func TestTaterTVHLSArgsContinueTimestampsAcrossItems(t *testing.T) {
	args := buildTaterTVChannelHLSArgsWithTimeline(
		config.TranscodingConfig{},
		transcodeProfiles["hdmi_1080p"],
		"none",
		transcodeCodecH264,
		"/media/commercial.mp4",
		0,
		30,
		125.375,
		"",
		"",
		"/tmp/hls/index.m3u8",
		"/tmp/hls/seg-%05d.ts",
	)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-output_ts_offset 125.375000 -f hls") {
		t.Fatalf("expected continuous output timestamp offset in HLS args: %s", joined)
	}
}

func TestTaterTVHLSNextTimestampUsesProducedDurationsAndGuard(t *testing.T) {
	session := &taterTVHLSSession{segments: []taterTVHLSSegment{
		{Duration: 2.002},
		{Duration: 2.002},
		{Duration: 1.371},
		{Duration: math.NaN()},
	}}
	if got := session.nextTimestampOffsetSeconds(); math.Abs(got-5.425) > 0.000001 {
		t.Fatalf("expected produced segment timeline and guard 5.425, got %.6f", got)
	}

	session.segments = append(session.segments, taterTVHLSSegment{
		Duration:      2,
		Discontinuity: true,
	})
	if got := session.nextTimestampOffsetSeconds(); math.Abs(got-7.475) > 0.000001 {
		t.Fatalf("expected one guard per completed item, got %.6f", got)
	}
}

func TestTaterTVChannelLogoOverlayPositions(t *testing.T) {
	profile := transcodeProfiles["crt_480p"]
	tests := []struct {
		position string
		x        string
		y        string
	}{
		{position: "top_left", x: "x=12", y: "y=13"},
		{position: "top_right", x: "x=W-w-12", y: "y=13"},
		{position: "bottom_left", x: "x=12", y: "y=H-h-13"},
		{position: "bottom_right", x: "x=W-w-12", y: "y=H-h-13"},
		{position: "", x: "x=W-w-12", y: "y=H-h-13"},
	}

	for _, tt := range tests {
		filter := taterTVChannelLogoFilter("", profile, tt.position)
		if !strings.Contains(filter, "overlay="+tt.x+":"+tt.y+":") {
			t.Fatalf("position %q produced unexpected overlay filter: %s", tt.position, filter)
		}
	}
}

func TestTaterTVChannelLogoIsHiddenForInterstitials(t *testing.T) {
	logo := "/tmp/channel-logo.png"
	if got := taterTVLogoForItem(taterTVStreamItem{Kind: "movie"}, logo); got != logo {
		t.Fatalf("movie should retain channel logo, got %q", got)
	}
	if got := taterTVLogoForItem(taterTVStreamItem{Kind: "episode"}, logo); got != logo {
		t.Fatalf("episode should retain channel logo, got %q", got)
	}
	if got := taterTVLogoForItem(taterTVStreamItem{Kind: "commercial"}, logo); got != "" {
		t.Fatalf("commercial should not receive channel logo, got %q", got)
	}
	if got := taterTVLogoForItem(taterTVStreamItem{Kind: "bumper"}, logo); got != "" {
		t.Fatalf("bumper should not receive channel logo, got %q", got)
	}
}

func TestTaterTVHLSPlaylistIncludesTokenAndDiscontinuity(t *testing.T) {
	session := &taterTVHLSSession{
		publicID:       "live",
		number:         "02",
		profileID:      "hdmi_1080p",
		requestedAccel: "auto",
		accessed:       time.Now(),
		segments: []taterTVHLSSegment{
			{Sequence: 0, Duration: 4, Path: "item-000/seg-00000.ts"},
			{Sequence: 1, Duration: 4, Path: "item-001/seg-00000.ts", Discontinuity: true},
		},
	}
	playlist := session.playlist("player token")

	if !strings.Contains(playlist, "#EXT-X-DISCONTINUITY") {
		t.Fatalf("expected discontinuity marker in playlist: %s", playlist)
	}
	if !strings.Contains(playlist, "player_token=player+token") {
		t.Fatalf("expected per-request player token in segment URLs: %s", playlist)
	}
	if !strings.Contains(playlist, "/api/tater/tv/channel/02/hls/live/item-001/seg-00000.ts") {
		t.Fatalf("expected HLS segment URL in playlist: %s", playlist)
	}
}

func TestTaterTVHLSPlaylistIncludesAuthenticatedFMP4Maps(t *testing.T) {
	session := &taterTVHLSSession{
		publicID:       "live",
		number:         "08",
		profileID:      "hdmi_4k",
		requestedAccel: "qsv",
		preferredCodec: transcodeCodecHEVC,
		hdrFormats:     []string{"hdr10", "hlg"},
		accessed:       time.Now(),
		segments: []taterTVHLSSegment{
			{Sequence: 0, Duration: 2, Path: "item-00000/seg-00000.m4s", InitPath: "item-00000/init.mp4"},
			{Sequence: 1, Duration: 2, Path: "item-00001/seg-00000.m4s", InitPath: "item-00001/init.mp4", Discontinuity: true},
		},
	}
	playlist := session.playlist("player token")

	if !strings.Contains(playlist, "#EXT-X-VERSION:7") {
		t.Fatalf("expected fragmented-MP4 playlist version: %s", playlist)
	}
	for _, expected := range []string{
		"#EXT-X-MAP:URI=\"/api/tater/tv/channel/08/hls/live/item-00000/init.mp4?",
		"#EXT-X-MAP:URI=\"/api/tater/tv/channel/08/hls/live/item-00001/init.mp4?",
		"item-00000/seg-00000.m4s?",
		"tater_hdr_formats=hdr10%2Chlg",
		"player_token=player+token",
	} {
		if !strings.Contains(playlist, expected) {
			t.Fatalf("expected %q in fragmented-MP4 playlist: %s", expected, playlist)
		}
	}
}

func TestParseTaterTVHLSPlaylistCarriesInitializationMap(t *testing.T) {
	playlistPath := filepath.Join(t.TempDir(), "index.m3u8")
	playlist := "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:2.002,\nseg-00000.m4s\n"
	if err := os.WriteFile(playlistPath, []byte(playlist), 0o644); err != nil {
		t.Fatal(err)
	}
	segments, err := parseTaterTVHLSPlaylist(playlistPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 1 || segments[0].File != "seg-00000.m4s" || segments[0].InitFile != "init.mp4" {
		t.Fatalf("unexpected fragmented-MP4 parse result: %#v", segments)
	}
}

func TestTaterTVHLSPlaylistUsesSmallLiveWindow(t *testing.T) {
	session := &taterTVHLSSession{
		publicID:       "live",
		number:         "02",
		profileID:      "hdmi_1080p",
		requestedAccel: "auto",
		accessed:       time.Now(),
	}
	for i := 0; i < taterTVHLSPlaylistLimit+8; i++ {
		session.segments = append(session.segments, taterTVHLSSegment{
			Sequence:      int64(i),
			Duration:      2,
			Path:          fmt.Sprintf("item-%05d/seg-00000.ts", i),
			Discontinuity: i > 0 && i%4 == 0,
		})
	}
	playlist := session.playlist("token")

	if strings.Contains(playlist, "item-00000/seg-00000.ts") {
		t.Fatalf("playlist should not include stale early segments: %s", playlist)
	}
	if !strings.Contains(playlist, "#EXT-X-MEDIA-SEQUENCE:8") {
		t.Fatalf("expected playlist to start near live edge: %s", playlist)
	}
	if !strings.Contains(playlist, "#EXT-X-DISCONTINUITY-SEQUENCE:1") {
		t.Fatalf("expected dropped discontinuities to be counted: %s", playlist)
	}
	if !strings.Contains(playlist, "#EXT-X-START:TIME-OFFSET=-4.000,PRECISE=YES") {
		t.Fatalf("expected live-edge start hint: %s", playlist)
	}
}

func TestRunTaterTVChannelSegmentsSkipsFailedSegment(t *testing.T) {
	ffmpegPath := filepath.Join(t.TempDir(), "ffmpeg")
	script := `#!/bin/sh
case "$*" in
  *bad-commercial.mp4*) echo "bad commercial" >&2; exit 2 ;;
esac
printf "segment-ok"
`
	if err := os.WriteFile(ffmpegPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	recorder := httptest.NewRecorder()
	err := runTaterTVChannelSegments(
		ctx,
		ffmpegPath,
		config.TranscodingConfig{},
		transcodeProfiles["crt_480p"],
		"none",
		transcodeCodecH264,
		taterTVStreamWriter{w: recorder},
		nil,
		nil,
		taterTVChannel{Number: "02", Title: "Test"},
		[]taterTVStreamItem{
			{Title: "Bad Ad", Kind: "commercial", Path: "bad-commercial.mp4", DurationSeconds: 30, FullDuration: 30},
			{Title: "Next Video", Kind: "movie", Path: "next-video.mkv", DurationSeconds: 30, FullDuration: 30},
		},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if body := recorder.Body.String(); body != "segment-ok" {
		t.Fatalf("expected successful segment output after failed commercial, got %q", body)
	}
}

func TestTaterTVProgramHLSSkipsFailedItem(t *testing.T) {
	ffmpegPath := filepath.Join(t.TempDir(), "ffmpeg")
	script := `#!/bin/sh
case "$*" in
  *bad-commercial.mp4*) echo "bad commercial" >&2; exit 2 ;;
esac
pattern=""
playlist=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-hls_segment_filename" ]; then pattern="$arg"; fi
  playlist="$arg"
  prev="$arg"
done
mkdir -p "$(dirname "$playlist")"
segment="$(printf "$pattern" 0)"
printf "segment-ok" > "$segment"
cat > "$playlist" <<EOF
#EXTM3U
#EXT-X-TARGETDURATION:4
#EXTINF:4.000,
$(basename "$segment")
EOF
`
	if err := os.WriteFile(ffmpegPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	session := &taterTVHLSSession{
		number:     "02",
		ffmpegPath: ffmpegPath,
		profileID:  "crt_480p",
		profile:    transcodeProfiles["crt_480p"],
		accel:      "none",
		channel:    taterTVChannel{Number: "02", Title: "Test"},
		root:       t.TempDir(),
		seen:       map[string]bool{},
		accessed:   time.Now(),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := session.transcodeProgramSegments(ctx, []taterTVStreamItem{
		{Title: "Bad Ad", Kind: "commercial", Path: "bad-commercial.mp4", DurationSeconds: 30, FullDuration: 30},
		{Title: "Next Video", Kind: "movie", Path: "next-video.mkv", DurationSeconds: 30, FullDuration: 30},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(session.segments) != 1 {
		t.Fatalf("expected one good HLS segment after failed item, got %#v", session.segments)
	}
	if !strings.Contains(session.segments[0].Path, "item-00001/seg-00000.ts") {
		t.Fatalf("expected segment from second item, got %#v", session.segments[0])
	}
}

func TestTaterTVProgramHLSStopsAfterSessionGoesIdle(t *testing.T) {
	tempDir := t.TempDir()
	ffmpegPath := filepath.Join(tempDir, "ffmpeg")
	startsPath := filepath.Join(tempDir, "starts")
	script := fmt.Sprintf(`#!/bin/sh
printf 'start\n' >> %q
exec sleep 30
`, startsPath)
	if err := os.WriteFile(ffmpegPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	session := &taterTVHLSSession{
		number:     "02",
		ffmpegPath: ffmpegPath,
		profileID:  "crt_480p",
		profile:    transcodeProfiles["crt_480p"],
		accel:      "none",
		channel:    taterTVChannel{Number: "02", Title: "Test"},
		root:       t.TempDir(),
		seen:       map[string]bool{},
		accessed:   time.Now().Add(-taterTVHLSIdleTimeout - time.Second),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := session.transcodeProgramSegments(ctx, []taterTVStreamItem{
		{Title: "First Video", Kind: "movie", Path: "first.mkv", DurationSeconds: 30, FullDuration: 30},
		{Title: "Second Video", Kind: "movie", Path: "second.mkv", DurationSeconds: 30, FullDuration: 30},
	}, ""); err != nil {
		t.Fatal(err)
	}

	starts, err := os.ReadFile(startsPath)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(starts), "start\n"); count != 1 {
		t.Fatalf("expected idle session to stop after one FFmpeg process, got %d starts", count)
	}
}
