package cmd

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/api"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestIsDirectFileStreamPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "stream endpoint", path: "/api/files/stream", want: true},
		{name: "stream subpath", path: "/api/files/stream/movie.mkv", want: true},
		{name: "activity history", path: "/api/files/streams/history", want: false},
		{name: "active streams", path: "/api/files/active-streams", want: false},
		{name: "similar endpoint", path: "/api/files/stream-info", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isDirectFileStreamPath(test.path); got != test.want {
				t.Fatalf("isDirectFileStreamPath(%q) = %v, want %v", test.path, got, test.want)
			}
		})
	}
}

func TestLoopbackOnly(t *testing.T) {
	t.Setenv("TATER_TUBE_SERVER_LOOPBACK_ONLY", "")
	if listenAddress(8123) != ":8123" {
		t.Fatal("default LAN listener changed")
	}
	t.Setenv("TATER_TUBE_SERVER_LOOPBACK_ONLY", "1")
	if listenAddress(8123) != "127.0.0.1:8123" {
		t.Fatal("isolated mode must listen only on localhost")
	}
}

func TestHTTPServerStreamsGameDownloadsBeforeEOF(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("multi-gigabyte fixed HTTP lengths require a 64-bit server")
	}
	for _, test := range []struct {
		name, route, requestPath string
		size                     int64
	}{
		{"Xbox install", "/api/v1/player/games/xbox/:id/stream", "/api/v1/player/games/xbox/fixture/stream?version=sample&offset=0", int64(1)<<32 + 128},
		{"Game Center ROM", "/api/v1/player/games/files/:id", "/api/v1/player/games/files/fixture?version=sample&offset=0", 543878832},
		{"TaterPak dashboard ZIP", "/api/game-library/taterpak/:id/:format", "/api/game-library/taterpak/fixture/rom?version=sample&offset=0", -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			testHTTPGameDownloadStream(t, test.route, test.requestPath, test.size)
		})
	}
}

func testHTTPGameDownloadStream(t *testing.T, route, requestPath string, advertisedSize int64) {
	t.Helper()
	first := bytes.Repeat([]byte{0x5a}, 8192)
	stayOpen := make(chan struct{})
	app := fiber.New()
	app.Get(route, func(c *fiber.Ctx) error {
		if c.Get("Authorization") != "Bearer paired-player" {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		if c.Params("id") != "fixture" || c.Query("version") != "sample" || c.Query("offset") != "0" {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		reader, writer := io.Pipe()
		go func() {
			defer writer.Close()
			if _, err := writer.Write(first); err == nil {
				<-stayOpen
			}
		}()
		c.Set("X-Tater-Output", "game-download-fixture")
		return c.SendStream(reader, int(advertisedSize))
	})

	state := &api.Server{}
	state.SetReady(true)
	cfg := &config.Config{}
	getConfig := func() *config.Config { return cfg }
	streamHandler := api.NewStreamHandler(nil, nil, nil, getConfig)
	server := httptest.NewServer(createHTTPServer(state, app, streamHandler, nil, 0, getConfig).Handler)
	defer server.Close()
	defer close(stayOpen)
	client := &http.Client{Timeout: 4 * time.Second}

	response, err := client.Get(server.URL + requestPath)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	require.NoError(t, response.Body.Close())

	req, err := http.NewRequest(http.MethodGet, server.URL+requestPath, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer paired-player")
	response, err = client.Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "game-download-fixture", response.Header.Get("X-Tater-Output"))
	require.Equal(t, advertisedSize, response.ContentLength)
	got := make([]byte, len(first))
	_, err = io.ReadFull(response.Body, got)
	require.NoError(t, err)
	require.Equal(t, first, got)
	// The producer is still open. A buffering adapter cannot deliver these bytes.
}
