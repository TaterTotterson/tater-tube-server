package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestOfflineMediaRange(t *testing.T) {
	for _, test := range []struct {
		header     string
		start, end int64
		ok         bool
	}{
		{"bytes=0-9", 0, 9, true},
		{"bytes=8-", 8, 99, true},
		{"bytes=90-200", 90, 99, true},
		{"bytes=100-", 0, 0, false},
		{"bytes=-10", 0, 0, false},
		{"bytes=1-2,3-4", 0, 0, false},
	} {
		start, end, ok := offlineMediaRange(test.header, 100)
		require.Equal(t, test.ok, ok, test.header)
		if ok {
			require.Equal(t, test.start, start, test.header)
			require.Equal(t, test.end, end, test.header)
		}
	}
}

func TestOfflineMediaPreparedFileIsAuthorizedAndSeekable(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	root := t.TempDir()
	source := filepath.Join(root, "film.mp4")
	output, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "testsrc2=size=160x90:rate=24", "-t", "1", "-c:v", "mpeg4", source).CombinedOutput()
	require.NoError(t, err, string(output))
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", Name: "Movies",
		LibraryType: "movies", Paths: []string{root}}}
	const token = "offline-test-player"
	cfg.Players.Paired = []config.PlayerConfig{{ID: "owner", TokenHash: hashTaterSecret(token)}}
	s := &Server{config: &Config{DataDir: root}, configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Post("/api/offline", s.handleOfflineMediaPrepare)
	app.Get("/api/offline/:id", s.handleOfflineMediaStatus)
	app.Get("/api/offline/:id/file", s.handleOfflineMediaFile)
	body := []byte(`{"categoryId":"local:movies","source":0,"path":"film.mp4","profile":"switch"}`)
	call := func(method, path, auth, rangeHeader string, payload []byte) *http.Response {
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		res, err := app.Test(req, 5000)
		require.NoError(t, err)
		return res
	}
	unauthorized := call("POST", "/api/offline", "", "", body)
	require.Equal(t, 401, unauthorized.StatusCode)
	unauthorized.Body.Close()
	created := call("POST", "/api/offline", token, "", body)
	require.Equal(t, 200, created.StatusCode)
	var response struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.NewDecoder(created.Body).Decode(&response))
	created.Body.Close()
	require.Len(t, response.Data.ID, 64)
	statusPath := "/api/offline/" + response.Data.ID
	var size int64
	require.Eventually(t, func() bool {
		res := call("GET", statusPath, token, "", nil)
		defer res.Body.Close()
		var status struct {
			Data struct {
				State string `json:"state"`
				Size  int64  `json:"size"`
			} `json:"data"`
		}
		if json.NewDecoder(res.Body).Decode(&status) != nil {
			return false
		}
		size = status.Data.Size
		return status.Data.State == "ready"
	}, 30*time.Second, 100*time.Millisecond)
	require.Greater(t, size, int64(100))
	wrongPlayer := call("GET", statusPath+"/file", "wrong", "", nil)
	require.Equal(t, 401, wrongPlayer.StatusCode)
	wrongPlayer.Body.Close()
	partial := call("GET", statusPath+"/file", token, "bytes=0-31", nil)
	require.Equal(t, 206, partial.StatusCode)
	require.Equal(t, fmt.Sprintf("bytes 0-31/%d", size), partial.Header.Get("Content-Range"))
	data, err := io.ReadAll(partial.Body)
	require.NoError(t, err)
	partial.Body.Close()
	require.Len(t, data, 32)
	file, err := os.Open(filepath.Join(root, "offline-media", response.Data.ID+".mp4"))
	require.NoError(t, err)
	defer file.Close()
	want := make([]byte, 32)
	_, err = io.ReadFull(file, want)
	require.NoError(t, err)
	require.Equal(t, want, data)
	xboxBody := []byte(`{"categoryId":"local:movies","source":0,"path":"film.mp4","profile":"xbox"}`)
	xboxCreated := call("POST", "/api/offline", token, "", xboxBody)
	require.Equal(t, 200, xboxCreated.StatusCode)
	require.NoError(t, json.NewDecoder(xboxCreated.Body).Decode(&response))
	xboxCreated.Body.Close()
	require.Len(t, response.Data.ID, 64)
	xboxPath := "/api/offline/" + response.Data.ID
	require.Eventually(t, func() bool {
		res := call("GET", xboxPath, token, "", nil)
		defer res.Body.Close()
		var status struct {
			Data struct {
				State string `json:"state"`
			} `json:"data"`
		}
		return json.NewDecoder(res.Body).Decode(&status) == nil && status.Data.State == "ready"
	}, 30*time.Second, 100*time.Millisecond)
	xboxFile := call("GET", xboxPath+"/file", token, "bytes=0-3", nil)
	require.Equal(t, 206, xboxFile.StatusCode)
	riff, err := io.ReadAll(xboxFile.Body)
	require.NoError(t, err)
	xboxFile.Body.Close()
	require.Equal(t, []byte("RIFF"), riff)
}
