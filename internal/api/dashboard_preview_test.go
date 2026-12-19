package api

import (
	"encoding/json"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestDashboardSeekPreview(t *testing.T) {
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "shows", Name: "Shows", LibraryType: "tv", Paths: []string{t.TempDir(), root}}}
	cfg.SeekPreviews.Enabled = false // A Processor may have made the archive.
	db, err := database.NewDB(database.Config{Type: "sqlite", DatabasePath: filepath.Join(root, "preview.db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	s := &Server{configManager: &mockConfigManager{cfg: cfg}, queueRepo: database.NewRepository(db.Connection(), database.DialectSQLite), streamTracker: tracker}
	app := fiber.New()
	const list = "/api/files/active-streams"
	app.Get(list, s.handleGetActiveStreams)
	app.Get("/api"+dashboardPreviewPath+":key/:frame", s.handleDashboardPreview)

	const file = "Pilot + intro.mkv"
	movie := filepath.Join(root, file)
	content := []byte("sample media")
	require.NoError(t, os.WriteFile(movie, content, 0600))
	first, last := filepath.Join(root, "first.jpg"), filepath.Join(root, "last.jpg")
	writeTaterPlayerTestJPEG(t, first, 160, 90, color.RGBA{R: 255, A: 255})
	writeTaterPlayerTestJPEG(t, last, 160, 90, color.RGBA{B: 255, A: 255})
	generate := func() {
		archive, err := os.Create(taterSeekPreviewPath(movie))
		require.NoError(t, err)
		require.NoError(t, writeTaterSeekBIF(t.Context(), archive, []string{first, first, last}))
		hash, err := taterMediaSampleFingerprint(movie, int64(len(content)))
		require.NoError(t, err)
		require.NoError(t, writeTaterSeekBIFIdentity(archive, int64(len(content)), hash))
		require.NoError(t, archive.Close())
	}
	request := func(path string, want int) *http.Response {
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		require.NoError(t, err)
		t.Cleanup(func() { resp.Body.Close() })
		require.Equal(t, want, resp.StatusCode, path)
		return resp
	}
	cards := func() map[string]dashboardStream {
		var result struct{ Data []dashboardStream }
		require.NoError(t, json.NewDecoder(request(list+"?artwork=dashboard", 200).Body).Decode(&result))
		rows := map[string]dashboardStream{}
		for _, row := range result.Data {
			rows[row.PlayerID] = row
		}
		return rows
	}
	a := nzbfilesystem.ActiveStream{PlayerID: "a", Source: "Local", CategoryID: "local:shows", SourceIndex: 1, MediaPath: file, MediaDuration: 30, PlaybackPosition: 0, Poster: "https://outside.invalid/?player_token=secret"}
	b := a
	b.PlayerID, b.PlaybackPosition = "b", 24.5
	tracker.SetPlayerPlaybackPresence(a, true)
	tracker.SetPlayerPlaybackPresence(b, true)
	rows := cards()
	require.Len(t, rows, 2)
	left, right := rows["a"].SeekPreview, rows["b"].SeekPreview
	require.Regexp(t, "^/api/files/active-streams/preview/[0-9a-f]{24}/0$", left)
	require.Equal(t, strings.TrimSuffix(left, "0")+"2", right)
	require.Equal(t, rows["a"].Poster, rows["b"].Poster)
	request(left, 204)
	require.NoFileExists(t, taterSeekPreviewPath(movie))
	generate()
	for url, ts := range map[string]string{left: "0", right: "20000"} {
		resp := request(url, 200)
		require.Equal(t, ts, resp.Header.Get("X-Thumbnail-Timestamp-Ms"))
		require.Equal(t, "image/jpeg", resp.Header.Get("Content-Type"))
		require.Contains(t, resp.Header.Get("Cache-Control"), "private")
		img, err := jpeg.Decode(resp.Body)
		require.NoError(t, err)
		r, _, blue, _ := img.At(0, 0).RGBA()
		require.Equal(t, url == left, r > blue)
	}
	a.PlaybackPosition = 9.999
	tracker.SetPlayerPlaybackPresence(a, true)
	require.Equal(t, left, cards()["a"].SeekPreview)
	a.PlaybackPosition = 10
	tracker.SetPlayerPlaybackPresence(a, true)
	require.Equal(t, strings.TrimSuffix(left, "0")+"1", cards()["a"].SeekPreview)
	a.PlaybackPosition = 0
	tracker.SetPlayerPlaybackPresence(a, true)
	require.Equal(t, left, cards()["a"].SeekPreview)
	tracker.SetPlayerPlaybackPresence(b, false)
	request(right, 404)
	request(strings.TrimSuffix(left, "0")+"-1", 404)
	request(strings.TrimSuffix(left, "0")+"999999999999", 404)
	require.NoError(t, os.WriteFile(movie, []byte("changed video"), 0600))
	request(left, 204)
	require.NoError(t, os.WriteFile(taterSeekPreviewPath(movie), []byte("invalid index"), 0600))
	request(left, 204)
	tracker.SetPlayerPlaybackPresence(a, false)
	request(left, 404)
}

func TestDashboardSeekPreviewPositionAndSource(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{root}}}
	path := filepath.Join(root, "video.mkv")
	require.NoError(t, os.WriteFile(path, []byte("video"), 0600))
	local := nzbfilesystem.ActiveStream{Source: "Local", FilePath: path, PlayerID: "office"}
	require.Equal(t, path, dashboardVideoPath(cfg, local))
	legacy := nzbfilesystem.ActiveStream{Poster: "/api/v1/player/artwork/local?category_id=local:movies&source=0&path=video.mkv&player_token=secret"}
	row := tracker.dashboardStreams([]nzbfilesystem.ActiveStream{legacy})[0]
	require.Regexp(t, "^/api/files/active-streams/preview/[0-9a-f]{24}/0$", row.SeekPreview)
	require.Equal(t, path, dashboardVideoPath(cfg, legacy))
	local.MediaPath, local.CategoryID = filepath.Base(path), "movies"
	tracker.SetPlayerPlaybackPresence(local, true)
	transfer := local
	transfer.PlaybackPosition = 91
	require.Zero(t, tracker.dashboardPlayback(transfer).PlaybackPosition)
	local.PlaybackPosition = 23
	tracker.SetPlayerPlaybackPresence(local, true)
	require.Equal(t, 23.0, tracker.dashboardPlayback(transfer).PlaybackPosition)
	local.LastActivity = time.Now().Add(-2 * playerPlaybackPresenceWindow)
	tracker.playbackPresences.Store("office", local)
	require.Equal(t, 91.0, tracker.dashboardPlayback(transfer).PlaybackPosition)
	require.Equal(t, 91.0, transfer.PlaybackPosition)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "video.mkv"), []byte("private"), 0600))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "link")))
	for _, bad := range []string{"../video.mkv", "link/video.mkv", path, "audio.mp3"} {
		local.MediaPath = bad
		require.Empty(t, dashboardVideoPath(cfg, local), bad)
	}
	local.MediaPath = "video.mkv"
	local.SourceIndex = 2
	require.Empty(t, dashboardVideoPath(cfg, local))
	require.Negative(t, dashboardPreviewFrame(nzbfilesystem.ActiveStream{Source: "Tube TV", MediaTitle: "Break"}))
	require.Negative(t, dashboardPreviewFrame(nzbfilesystem.ActiveStream{Source: "Discovery", FilePath: "https://outside.invalid/video.mp4"}))
}

func TestDashboardContinuousChannelChangesProgram(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	transfer := tracker.AddStream("Tube TV CH 3", "Tube TV", "Den", "127.0.0.1", "test", 0)
	tracker.SetPlayerID(transfer.ID, "den")
	tracker.SetTranscodingInfo(transfer.ID, "", "", "", "", "", false)
	tracker.SetPlayerPlaybackPresence(nzbfilesystem.ActiveStream{PlayerID: "den", MediaPath: "old.mkv", CategoryID: "movies", PlaybackPosition: 120}, true)
	program := tvProgram{category: "shows", path: "Pilot.mkv", offset: 120, duration: 300, segmentStarted: time.Now().Add(-4 * time.Second)}
	tracker.setTVProgram(transfer.ID, program)
	rows := tracker.dashboardStreams(tracker.GetActive())
	require.Len(t, rows, 1)
	require.Equal(t, "Pilot.mkv", rows[0].MediaPath)
	require.InDelta(t, 124, rows[0].PlaybackPosition, 1)
	require.True(t, strings.HasSuffix(rows[0].SeekPreview, "/12"))
	tracker.setTVProgram(transfer.ID, tvProgram{title: "Break", segmentStarted: time.Now()})
	require.Empty(t, tracker.dashboardStreams(tracker.GetActive())[0].SeekPreview)
	program.path, program.offset, program.segmentStarted = "Next.mkv", 0, time.Now()
	tracker.setTVProgram(transfer.ID, program)
	next := tracker.dashboardStreams(tracker.GetActive())[0]
	require.Equal(t, "Next.mkv", next.MediaPath)
	require.True(t, strings.HasSuffix(next.SeekPreview, "/0"))
	tracker.SetPlayerPlaybackPresence(nzbfilesystem.ActiveStream{PlayerID: "den"}, false)
	tracker.Remove(transfer.ID)
	final := tracker.GetHistory()[0]
	require.Equal(t, "Next.mkv", final.MediaPath)
	require.InDelta(t, 0, final.PlaybackPosition, 1)
}

func TestDashboardPreviewAfterTubeTVBreak(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	h := &TaterTVStreamHandler{streamTracker: tracker}
	session := &taterTVHLSSession{key: "channel", guideStartedAt: time.Now().Add(-145 * time.Second), channel: taterTVChannel{
		Number: "8", TotalDuration: 195, Schedule: []map[string]any{
			{"start": 0, "end": 135, "duration": 135, "kind": "commercial"},
			{"start": 135, "end": 195, "duration": 60, "mediaOffset": 80, "fullDuration": 140, "categoryId": "local:tv", "path": "Pilot.mkv"},
		}}}
	h.recordHLSPlayback(httptest.NewRequest(http.MethodGet, "/", nil), session, &config.PlayerConfig{ID: "tv"}, 100)
	rows := tracker.dashboardStreams(tracker.GetActive())
	require.Len(t, rows, 1)
	require.InDelta(t, 90, rows[0].PlaybackPosition, 1)
	require.Equal(t, 140.0, rows[0].MediaDuration)
	require.True(t, strings.HasSuffix(rows[0].SeekPreview, "/9"))
}
