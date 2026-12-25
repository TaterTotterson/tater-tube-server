package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/gameshare"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestGameSharingAPI(t *testing.T) {
	// Keep the Unix socket path short on macOS.
	dir, err := os.MkdirTemp("/tmp", "tater-share-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	app := fiber.New()
	socket := filepath.Join(dir, "control.sock")
	roms := gameShareService{socket: socket, route: gameshare.ROMSharePath}
	mister := gameShareService{socket: socket, route: gameshare.MiSTerPath}
	app.Get("/rom-share", roms.settings)
	app.Post("/rom-share", roms.settings)
	app.Get("/mister", mister.settings)
	app.Post("/mister", mister.settings)
	check := func(path, body, origin string, code int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "http://tater.local:8080"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, code, resp.StatusCode, string(b))
		require.NotContains(t, string(b), "test-password")
		return string(b)
	}
	require.Contains(t, check("/rom-share", "", "", 200), `"available":false`)
	body := `{"enabled":true,"user":"roms","share":"TaterROMs","password":"test-password"}`
	check("/rom-share", body, "http://unrelated.local", 403)
	check("/rom-share", strings.Replace(body, "TaterROMs", "[bad]", 1), "", 400)
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)
	fake := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opts := gameshare.ROMShareDefaults()
		if r.URL.Path == "/mister" {
			opts = gameshare.MiSTerDefaults()
		}
		opts.Enabled = true
		if r.Method == "POST" {
			var update gameshare.Update
			if json.NewDecoder(r.Body).Decode(&update) != nil || update.Password != "test-password" || update.Options != opts {
				http.Error(w, "wrong update", 400)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(gameshare.Status{Options: opts, Available: true, Folder: true, Running: true, Configured: true})
	})}
	go func() { _ = fake.Serve(ln) }()
	defer fake.Close()
	require.Contains(t, check("/rom-share", body, "http://tater.local:8080", 200), `"running":true`)
	misterBody := strings.NewReplacer("roms", "mister", "TaterROMs", "TaterMiSTer").Replace(body)
	check("/mister", misterBody, "http://unrelated.local", 403)
	require.Contains(t, check("/mister", misterBody, "http://tater.local:8080", 200), "TaterMiSTer")
}
