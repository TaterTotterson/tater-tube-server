package api

import (
	"encoding/json"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestDashboardActiveStreamPosters(t *testing.T) {
	root := t.TempDir()
	movie := filepath.Join(root, "Movies", "Drift", "Drift.mkv")
	episode := filepath.Join(root, "TV", "Orbit", "Season 1", "Pilot.mkv")
	for _, name := range []string{movie, episode} {
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0755))
		require.NoError(t, os.WriteFile(name, []byte("video"), 0600))
	}
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	writeTaterPlayerTestJPEG(t, filepath.Join(root, "Movies", "Drift", "poster.jpg"), 160, 240, red)
	writeTaterPlayerTestJPEG(t, filepath.Join(root, "TV", "Orbit", "poster.jpg"), 160, 240, blue)
	writeTaterPlayerTestJPEG(t, filepath.Join(filepath.Dir(episode), "poster.jpg"), 160, 240, red)
	cfg := config.DefaultConfig(t.TempDir())
	enabled := true
	cfg.LocalMedia.Enabled = &enabled
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{
		{ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{filepath.Join(root, "Movies")}, Enabled: &enabled},
		{ID: "tv", Name: "TV", LibraryType: "tv", Paths: []string{filepath.Join(root, "TV")}, Enabled: &enabled},
	}
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	s := &Server{configManager: config.NewManager(cfg, ""), streamTracker: tracker}
	app := fiber.New()
	const list = "/api/files/active-streams"
	app.Get(list, s.handleGetActiveStreams)
	app.Get("/api"+dashboardArtworkPath+":key", s.handleDashboardPoster)
	request := func(path string, status int) *http.Response {
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		require.NoError(t, err)
		t.Cleanup(func() { resp.Body.Close() })
		require.Equal(t, status, resp.StatusCode, path)
		return resp
	}
	movieRecord := nzbfilesystem.ActiveStream{PlayerID: "a", UserName: "Bedroom", FilePath: movie, Source: "Local"}
	showRecord := nzbfilesystem.ActiveStream{PlayerID: "b", UserName: "Office", FilePath: "Pilot", MediaTitle: "Pilot", SeriesTitle: "Orbit", Poster: "/api/v1/player/artwork/local?category_id=local:tv&source=0&path=Orbit/Season%201/Pilot.mkv&player_token=secret", Backdrop: "/other?player_token=secret"}
	tracker.SetPlayerPlaybackPresence(movieRecord, true)
	tracker.SetPlayerPlaybackPresence(showRecord, true)
	fetch := func() map[string]string {
		body, err := io.ReadAll(request(list+"?artwork=dashboard", 200).Body)
		require.NoError(t, err)
		require.NotContains(t, string(body), "secret")
		var result struct {
			Data []nzbfilesystem.ActiveStream `json:"data"`
		}
		require.NoError(t, json.Unmarshal(body, &result))
		keys := map[string]string{}
		for _, stream := range result.Data {
			require.Regexp(t, "^/api/files/active-streams/artwork/[0-9a-f]{24}$", stream.Poster)
			keys[stream.PlayerID] = stream.Poster
		}
		return keys
	}
	urls := fetch()
	require.Len(t, urls, 2)
	require.NotEqual(t, urls["a"], urls["b"])
	for id, path := range urls {
		resp := request(path, 200)
		require.Equal(t, "image/jpeg", resp.Header.Get("Content-Type"))
		img, err := jpeg.Decode(resp.Body)
		require.NoError(t, err)
		r, _, b, _ := img.At(2, 2).RGBA()
		require.Equal(t, id == "a", r > b, "wrong poster for %s", id)
	}
	movieRecord.PlaybackPosition = 120
	tracker.SetPlayerPlaybackPresence(movieRecord, true)
	require.Equal(t, urls, fetch())
	require.Contains(t, tracker.GetActive()[1].Poster, "player_token=secret")
	tracker.SetPlayerPlaybackPresence(showRecord, false)
	request(urls["b"], 404)
	movieRecord.FilePath = filepath.Join(root, "outside.mkv")
	tracker.SetPlayerPlaybackPresence(movieRecord, true)
	request(fetch()["a"], 204)
}

func TestDashboardTubeTVProgramChanges(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	handler := &TaterTVStreamHandler{streamTracker: tracker}
	session := &taterTVHLSSession{key: "channel", channel: taterTVChannel{Number: "1", Title: "Test", TotalDuration: 180, Schedule: []map[string]any{
		{"start": 0, "end": 60, "duration": 60, "title": "First", "categoryId": "local:movies", "path": "one.mkv"},
		{"start": 60, "end": 120, "duration": 60, "title": "Second", "categoryId": "local:movies", "path": "two.mkv"},
		{"start": 120, "end": 180, "duration": 60, "title": "Break", "kind": "bumper", "categoryId": "local:movies", "path": "bumper.mkv"},
	}}}
	var oldKey string
	for i, title := range []string{"First", "Second", "Break"} {
		session.guideStartedAt = time.Now().Add(-time.Duration(i*60+1) * time.Second)
		handler.recordHLSPlayback(httptest.NewRequest(http.MethodGet, "/", nil), session, &config.PlayerConfig{ID: "player"}, 100)
		rows := tracker.GetActive()
		require.Len(t, rows, 1)
		require.Equal(t, title, rows[0].MediaTitle)
		require.Equal(t, "Tube TV CH 1 - Test", rows[0].FilePath)
		key := dashboardArtworkKey(rows[0])
		require.NotEqual(t, oldKey, key)
		if i == 2 {
			require.Empty(t, key)
		} else {
			require.NotEmpty(t, key)
		}
		oldKey = key
	}
}
