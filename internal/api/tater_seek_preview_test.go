package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaterSeekPreviewLifecycleAndPlayerThumbnail(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || effectiveFFprobePath(ffmpeg) == "" {
		t.Skip("FFmpeg and FFprobe are needed for the seek preview integration test")
	}
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	assert.False(t, cfg.SeekPreviews.Enabled)
	cfg.SeekPreviews.Enabled = true
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{root}}}
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.Transcoding.HardwareAcceleration = "none"
	cfg.Players.Paired = []config.PlayerConfig{{ID: "test-player", TokenHash: hashTaterSecret("test-token")}}

	db, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(root, "preview.db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := database.NewRepository(db.Connection(), database.DialectSQLite)
	server := &Server{configManager: &mockConfigManager{cfg: cfg}, queueRepo: repo}
	app := fiber.New()
	app.Get("/api/v1/player/seek-preview", server.handleTaterPlayerSeekPreview)
	app.Post("/api/v1/player/playback/sessions", server.handleTaterPlayerPlaybackSession)

	sample := func(filename, color string) string {
		path := filepath.Join(root, filename)
		output, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i",
			"color="+color+":size=160x120:rate=10:duration=25", "-c:v", "mpeg4", "-g", "20", path).CombinedOutput()
		require.NoError(t, err, "%s", output)
		return path
	}
	request := func(path, token string, want int) (*http.Response, []byte) {
		query := url.Values{"category_id": {"movies"}, "source": {"0"}, "path": {filepath.Base(path)}, "position_ms": {"15000"}}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/player/seek-preview?"+query.Encode(), nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, want, resp.StatusCode, "%s", body)
		return resp, body
	}

	media := sample("Movie + trailer.mkv", "red")
	emby := filepath.Join(root, "Movie + trailer-320-10.bif")
	require.NoError(t, os.WriteFile(emby, []byte("original Emby file"), 0644))
	mediaFile := taterLocalLibraryFileIndex{CategoryID: "movies", LibraryType: "movies", SourceIndex: 0, Path: filepath.Base(media)}
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), taterLocalLibraryIndex{
		Schema: taterLocalLibraryIndexSchema, Files: []taterLocalLibraryFileIndex{mediaFile},
	}))
	service := newTaterSeekPreviewService(server)
	service.scan(t.Context(), cfg, true, nil)
	status := service.snapshot()
	require.Equal(t, 1, status.Created, "%s", status.LastError)
	assert.Equal(t, "idle", status.State)
	request(media, "", http.StatusUnauthorized)
	response, first := request(media, "test-token", http.StatusOK)
	assert.Equal(t, "image/jpeg", response.Header.Get("Content-Type"))
	assert.Equal(t, "10000", response.Header.Get("X-Thumbnail-Timestamp-Ms"))
	thumbnail, err := jpeg.DecodeConfig(bytes.NewReader(first))
	require.NoError(t, err)
	assert.Equal(t, 320, thumbnail.Width)
	assert.Equal(t, 240, thumbnail.Height)
	playbackBody, err := json.Marshal(taterPlaybackSessionRequest{
		StreamURL: taterLocalStreamURL("http://tube.local", "movies", 0, filepath.Base(media), "test-token"),
		MediaType: "movie", Capabilities: taterPlaybackCapabilities{CapabilityVersion: 1},
	})
	require.NoError(t, err)
	playback := httptest.NewRequest(http.MethodPost, "http://tube.local/api/v1/player/playback/sessions", bytes.NewReader(playbackBody))
	playback.Header.Set("Authorization", "Bearer test-token")
	playback.Header.Set("Content-Type", "application/json")
	session, err := app.Test(playback)
	require.NoError(t, err)
	defer session.Body.Close()
	require.Equal(t, http.StatusOK, session.StatusCode)
	var plan struct{ Data taterPlaybackSessionResponse }
	require.NoError(t, json.NewDecoder(session.Body).Decode(&plan))
	require.NotNil(t, plan.Data.SeekPreview)
	assert.Equal(t, 10000, plan.Data.SeekPreview.IntervalMS)
	previewURL, err := url.Parse(plan.Data.SeekPreview.ThumbnailURL)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/player/seek-preview", previewURL.Path)
	assert.Equal(t, filepath.Base(media), previewURL.Query().Get("path"))
	assert.Empty(t, previewURL.Query().Get("player_token"))
	// Simulate a playback server with an independent database and generation
	// disabled. Its first request must adopt the Processor's existing archive.
	playbackDB, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(root, "playback.db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = playbackDB.Close() })
	cfg.SeekPreviews.Enabled = false
	server.queueRepo = database.NewRepository(playbackDB.Connection(), database.DialectSQLite)
	_, adopted := request(media, "test-token", http.StatusOK)
	assert.Equal(t, first, adopted)
	_, exists, err := server.queueRepo.GetTaterSeekPreview(t.Context(), media)
	require.NoError(t, err)
	assert.True(t, exists)
	server.queueRepo = repo
	cfg.SeekPreviews.Enabled = true

	foreign, err := os.ReadFile(emby)
	require.NoError(t, err)
	assert.Equal(t, "original Emby file", string(foreign))

	created, err := prepareTaterSeekPreview(t.Context(), cfg, repo, media)
	require.NoError(t, err)
	assert.False(t, created)
	touched := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(media, touched, touched))
	created, err = prepareTaterSeekPreview(t.Context(), cfg, repo, media)
	require.NoError(t, err)
	assert.False(t, created, "a timestamp-only change should reuse the archive")
	newPath := filepath.Join(root, "Different filename.mkv")
	require.NoError(t, os.Rename(media, newPath))
	require.NoError(t, os.Rename(taterSeekPreviewPath(media), taterSeekPreviewPath(newPath)))
	created, err = prepareTaterSeekPreview(t.Context(), cfg, repo, newPath)
	require.NoError(t, err)
	assert.False(t, created, "moving a video with its BIF should reuse the archive")

	replacement := sample("replacement.mkv", "blue")
	require.NoError(t, os.Rename(replacement, newPath))
	request(newPath, "test-token", http.StatusNotFound)
	created, err = prepareTaterSeekPreview(t.Context(), cfg, repo, newPath)
	require.NoError(t, err)
	assert.True(t, created)
	_, refreshed := request(newPath, "test-token", http.StatusOK)
	assert.NotEqual(t, first, refreshed)
	request(emby, "test-token", http.StatusNotFound)
}

func TestTaterSeekPreviewYieldsToMarkerScan(t *testing.T) {
	coordinator := newTaterProcessingCoordinator()
	preview, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.True(t, coordinator.tryStartSeekPreview(cancel))
	assert.False(t, coordinator.tryStartMarker(), "markers should cancel the preview before acquiring the worker")
	assert.ErrorIs(t, preview.Err(), context.Canceled)
	coordinator.finishSeekPreview()
	require.True(t, coordinator.tryStartMarker())
	assert.False(t, coordinator.tryStartSeekPreview(cancel))
	coordinator.finishMarker()
}

func TestTaterSeekPreviewDoesNotTriggerAnotherLibraryScan(t *testing.T) {
	root := t.TempDir()
	video := filepath.Join(root, "Episode.mkv")
	roots := []taterLocalLibraryMonitorRoot{{CategoryID: "tv", Path: root}}
	assert.Equal(t, []string{"tv"}, taterLocalLibraryEventCategories(video, roots))
	assert.Empty(t, taterLocalLibraryEventCategories(taterSeekPreviewPath(video), roots))
}
