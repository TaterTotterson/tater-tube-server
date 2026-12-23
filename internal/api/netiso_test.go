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

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestNetISOAPI(t *testing.T) {
	// Keep the Unix socket path short on macOS.
	dir, err := os.MkdirTemp("/tmp", "tater-netiso-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	n := netISOService{socket: filepath.Join(dir, "control.sock"), root: t.TempDir()}
	require.NoError(t, os.WriteFile(filepath.Join(n.root, "Example.cso"), []byte("disc"), 0600))
	cfg := &config.Config{}
	cfg.Players.Paired = []config.PlayerConfig{{ID: "console", TokenHash: hashTaterSecret("paired")}}
	server := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Get("/player", n.player(server))
	app.Get("/settings", n.settings)
	app.Post("/settings", n.settings)
	mister := netISOService{socket: n.socket, route: netiso.MiSTerPath}
	app.Get("/mister", mister.settings)
	app.Post("/mister", mister.settings)
	connectX := netISOService{socket: n.socket, route: netiso.ConnectXPath}
	app.Get("/xbox360", connectX.settings)
	app.Post("/xbox360", connectX.settings)
	check := func(path, body, origin, token string, code int) string {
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
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := app.Test(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, code, resp.StatusCode, string(b))
		require.NotContains(t, string(b), "test-password")
		require.NotContains(t, string(b), n.root)
		return string(b)
	}
	check("/player", "", "", "", 401)
	check("/player", "", "", "paired", 204)
	require.Contains(t, check("/settings", "", "", "", 200), `"available":false`)
	require.Contains(t, check("/mister", "", "", "", 200), `"share":"TaterMiSTer"`)
	require.Contains(t, check("/xbox360", "", "", "", 200), `"share":"xbox360"`)
	cxBody := `{"enabled":true,"user":"xbox360","share":"xbox360","clientIP":"192.168.1.25","password":"test-password"}`
	check("/xbox360", cxBody, "http://unrelated.local", "", 403)
	check("/xbox360", strings.Replace(cxBody, "192.168.1.25", "0.0.0.0", 1), "", "", 400)
	check("/mister", cxBody, "", "", 400)
	body := `{"enabled":true,"user":"xbox","share":"TaterXbox","password":"test-password"}`
	check("/settings", body, "http://unrelated.local", "", 403)
	check("/settings", strings.Replace(body, "TaterXbox", "[bad]", 1), "", "", 400)
	ln, err := net.Listen("unix", n.socket)
	require.NoError(t, err)
	fake := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opts := netiso.Defaults()
		if r.URL.Path == "/mister" {
			opts = netiso.MiSTerDefaults()
		} else if r.URL.Path == netiso.ConnectXPath {
			opts = netiso.ConnectXDefaults()
			opts.ClientIP = "192.168.1.25"
		}
		opts.Enabled = true
		if r.Method == "POST" {
			var update netiso.Update
			if json.NewDecoder(r.Body).Decode(&update) != nil || update.Password != "test-password" || update.Options != opts {
				http.Error(w, "wrong update", 400)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(netiso.Status{Options: opts, Available: true, Folder: true, Running: true, Configured: true})
	})}
	go func() { _ = fake.Serve(ln) }()
	defer fake.Close()
	require.Contains(t, check("/settings", body, "http://tater.local:8080", "", 200), `"running":true`)
	misterBody := strings.NewReplacer("xbox", "mister", "TaterXbox", "TaterMiSTer").Replace(body)
	check("/mister", misterBody, "http://unrelated.local", "", 403)
	require.Contains(t, check("/mister", misterBody, "http://tater.local:8080", "", 200), "TaterMiSTer")
	require.Contains(t, check("/xbox360", cxBody, "http://tater.local:8080", "", 200), `"clientIP":"192.168.1.25"`)
	require.Contains(t, check("/xbox360", "", "", "", 200), `"running":true`)
	require.Contains(t, check("/settings", "", "", "", 200), "TaterXbox")
	games := check("/player", "", "", "paired", 200)
	require.Contains(t, games, `"path":"Example.cso"`)
	require.NotContains(t, games, "TaterXbox")
	require.NotContains(t, games, "user")
}
