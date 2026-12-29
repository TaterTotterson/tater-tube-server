package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestConsolePlayStateFeedsTaterViewingHistory(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultConfig(dir)
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", Name: "Retro", TokenHash: hashTaterSecret("paired")}}
	db, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(dir, "viewing.db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := database.NewRepository(db.Connection(), database.DialectSQLite)
	s := &Server{configManager: &mockConfigManager{cfg: cfg}, queueRepo: repo}
	app := fiber.New()
	app.Post("/playstate", s.handleTaterPlayStateSave)
	body := map[string]any{
		"title": "Example Movie", "categoryId": "local:movies", "path": "Example Movie.mkv",
		"mediaType": "movie", "positionMs": 72000, "durationMs": 120000,
		"viewingEventId": "x360-example-session", "watchedMs": 63000,
	}
	for range 2 {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/playstate", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer paired")
		req.Header.Set("Content-Type", "application/json")
		response, err := app.Test(req)
		require.NoError(t, err)
		response.Body.Close()
		require.Equal(t, http.StatusOK, response.StatusCode)
	}
	events, err := repo.ListTaterViewingEvents(t.Context(), taterDefaultProfileID, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "retro", events[0].PlayerID)
	require.Equal(t, "local", events[0].Source)
	require.Equal(t, "Example Movie", events[0].Title)
	require.Equal(t, int64(72000), events[0].PositionMS)
	require.JSONEq(t, `{"watched_ms":63000}`, events[0].MetadataJSON)
	stored, err := loadTaterPlayStateStore(cfg)
	require.NoError(t, err)
	for _, state := range stored.Items {
		require.Empty(t, state.ViewingEventID)
		require.Zero(t, state.WatchedMS)
	}
}
