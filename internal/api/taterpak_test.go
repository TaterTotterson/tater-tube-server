package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/auth"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestGamePackingSwitchKeysUpload(t *testing.T) {
	t.Setenv("TATERPAK_SWITCH_KEYS", "")
	cfg := &Config{DataDir: t.TempDir()}
	settings := &config.Config{}
	settings.Auth.PasswordHash = "test-password-configured"
	newServer := func() *Server { return &Server{config: cfg, configManager: &mockConfigManager{cfg: settings}} }
	appFor := func(s *Server) *fiber.App {
		app := fiber.New()
		app.Use(func(c *fiber.Ctx) error {
			c.Locals(string(auth.UserContextKey), &database.User{IsAdmin: c.Get("X-Test-Admin") == "yes"})
			return c.Next()
		})
		app.Post("/game-library/taterpak/switch-keys", s.handleSwitchKeysUpload)
		app.Get("/game-library", s.handleGameDashboard)
		return app
	}
	s := newServer()
	app := appFor(s)
	saved := filepath.Join(s.gameDir(), "taterpak", ".switch", "prod.keys")
	request := func(app *fiber.App, method, route, origin, admin, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Test-Admin", admin)
		res, err := app.Test(req)
		require.NoError(t, err)
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, status, res.StatusCode, string(b))
		return b
	}
	const upload = "/game-library/taterpak/switch-keys"
	const fixture = "upload_fixture = 00112233\n"
	request(app, "POST", upload, "", "", fixture, 403)
	request(app, "POST", upload, "https://elsewhere.invalid", "yes", fixture, 403)
	request(app, "POST", upload, "", "yes", "not a keys file", 400)
	require.NoFileExists(t, saved)
	result := request(app, "POST", upload, "http://example.com", "yes", fixture, 200)
	require.Contains(t, string(result), `"switchKeysReady":true`)
	require.NotContains(t, string(result), "00112233")
	require.NotContains(t, string(result), saved)
	file, err := os.ReadFile(saved)
	require.NoError(t, err)
	require.Equal(t, fixture, string(file))
	info, err := os.Stat(saved)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	request(app, "POST", upload, "", "yes", strings.Repeat("x", gamelibrary.MaxSwitchKeysBytes+1), 413)
	request(app, "POST", upload, "", "yes", "\x00invalid", 400)
	result = request(appFor(newServer()), "GET", "/game-library", "", "yes", "", 200)
	require.Contains(t, string(result), `"switchKeysReady":true`)
	require.NotContains(t, string(result), "00112233")
	dir, err := os.Getwd()
	require.NoError(t, err)
	relative, err := filepath.Rel(dir, cfg.DataDir)
	require.NoError(t, err)
	result = request(appFor(&Server{config: &Config{DataDir: relative}}), "GET", "/game-library", "", "yes", "", 200)
	require.Contains(t, string(result), `"switchKeysReady":true`)
	file, err = os.ReadFile(saved)
	require.NoError(t, err)
	require.Equal(t, fixture, string(file))
}

func TestGamePackingAndDelivery(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker for end-to-end tests")
	}
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	cfg.Players.Paired = []config.PlayerConfig{{ID: "one", TokenHash: hashTaterSecret("one"), LastSeenAt: time.Now().UTC().Format(time.RFC3339)}}
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	defer s.games.Paks.Close()
	app := fiber.New()
	s.setupGamePlayers(app.Group("/api"))
	app.Post("/game-library/taterpak", s.handleGamePacking)
	app.Get("/game-library/taterpak/:id/:format", s.handleGameDownload)
	download := func(id, format string, status int) []byte {
		req := httptest.NewRequest("GET", "/game-library/taterpak/"+id+"/"+format, nil)
		res, err := app.Test(req, 5000)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, status, res.StatusCode)
		if status == 200 {
			require.Contains(t, res.Header.Get("Content-Disposition"), "attachment;")
			require.Contains(t, res.Header.Get("Cache-Control"), "no-store")
		}
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return b
	}
	sources := map[string]string{"NES/Example.nes": strings.Repeat("test game", 4096), "PSX/Disc.bin": strings.Repeat("original sector", 4096), "PSX/Disc.cue": "FILE \"Disc.bin\" BINARY\n TRACK 01 MODE2/2352\n"}
	for rel, content := range sources {
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), []byte(content), 0600))
	}
	scan := func() {
		require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}))
		require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
		require.Empty(t, s.games.Dashboard().Failure)
	}
	scan()
	before, _ := s.games.Snapshot()
	nesID := before.ManagedItems("nes")[0].ID
	psID := before.ManagedItems("psx")[0].ID
	require.Equal(t, sources["NES/Example.nes"], string(download(nesID, "rom", 200)))
	download(nesID, "tpak", 404)
	download(nesID, "backup", 404)
	download("missing", "tpak", 404)
	require.Len(t, before.Catalog.Games, 2)
	start := func(origin string, status int) {
		body, err := json.Marshal(map[string]any{"action": "manage", "system": "*", "confirmed": true, "revision": s.games.Dashboard().PackingRevision})
		require.NoError(t, err)
		req := httptest.NewRequest("POST", "/game-library/taterpak", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		res, err := app.Test(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, status, res.StatusCode)
		require.Eventually(t, func() bool { return !s.games.Dashboard().Packing.Running }, 5*time.Second, time.Millisecond)
	}
	start("https://elsewhere.invalid", 403)
	start("", 200)
	p := s.games.Dashboard().Packing
	require.Empty(t, p.Failure)
	require.Equal(t, 2, p.Packed)
	require.Positive(t, p.SourceBytes)
	require.Positive(t, p.PackedBytes)
	// Managed packing leaves a verified backup. A raw game added later
	// still wins if it conflicts with the virtual archive member.
	start("", 400)
	for rel, content := range sources {
		b, err := os.ReadFile(filepath.Join(root, ".TaterPak-Backups", rel))
		require.NoError(t, err)
		require.Equal(t, content, string(b))
		require.NoFileExists(t, filepath.Join(root, rel))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), b, 0600))
	}
	scan()
	require.Zero(t, s.games.Dashboard().Archives, "uncompressed originals win")
	offline := t.TempDir()
	for rel := range sources {
		require.NoError(t, os.Rename(filepath.Join(root, rel), filepath.Join(offline, filepath.Base(rel))))
	}
	scan()
	require.Equal(t, 2, s.games.Dashboard().Archives)
	archive, err := os.ReadFile(filepath.Join(root, "NES/Example.tpak"))
	require.NoError(t, err)
	require.Equal(t, archive, download(nesID, "tpak", 200))
	require.Equal(t, sources["NES/Example.nes"], string(download(nesID, "rom", 200)))
	disc := download(psID, "rom", 200)
	z, err := zip.NewReader(bytes.NewReader(disc), int64(len(disc)))
	require.NoError(t, err)
	require.Len(t, z.File, 2)
	for _, entry := range z.File {
		file, err := entry.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(file)
		require.NoError(t, err)
		file.Close()
		require.Equal(t, sources["PSX/"+entry.Name], string(data))
	}
	require.FileExists(t, filepath.Join(root, "PSX/Disc.tpak"))
	require.NoFileExists(t, filepath.Join(root, "PSX/Disc.cue"))
	get := func(name string, expected int) []byte {
		req := httptest.NewRequest("GET", "/api/v1/player/games/"+name, nil)
		req.Header.Set("Authorization", "Bearer one")
		res, err := app.Test(req, 5000)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, expected, res.StatusCode)
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return b
	}
	var response testAPIResponse[gamelibrary.Catalog]
	raw := get("catalog", 200)
	require.NotContains(t, string(raw), ".tpak")
	require.NotContains(t, string(raw), root)
	require.NoError(t, json.Unmarshal(raw, &response))
	require.Len(t, response.Data.Games, 2)
	seen := 0
	for i, g := range response.Data.Games {
		require.Equal(t, before.Catalog.Games[i].ID, g.ID, "same save history")
		for j, f := range g.Files {
			require.Equal(t, before.Catalog.Games[i].Files[j].ID, f.ID)
			data := get("files/"+f.ID, 200)
			require.Equal(t, f.Size, int64(len(data)))
			require.Equal(t, sources[map[string]string{"nes": "NES/", "psx": "PSX/"}[g.System]+f.Name], string(data))
			seen++
		}
	}
	require.Equal(t, 3, seen)
	filename := filepath.Join(root, "NES/Example.tpak")
	b, err := os.ReadFile(filename)
	require.NoError(t, err)
	b[len(b)-1] ^= 1
	require.NoError(t, os.WriteFile(filename, b, 0600))
	scan()
	get("files/"+before.Catalog.Games[0].Files[0].ID, 503)
}

func TestManagedPackingAPI(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker for end-to-end tests")
	}
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	defer s.games.Paks.Close()
	app := fiber.New()
	const url = "/game-library/taterpak"
	app.Get(url, s.handleGamePacking)
	app.Post(url, s.handleGamePacking)
	for _, rel := range []string{"NES/A.nes", "NES/C.nes", "SNES/B.sfc"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), bytes.Repeat([]byte("fixture"), 4000), 0600))
	}
	wait := func() {
		require.Eventually(t, func() bool { d := s.games.Dashboard(); return !d.Running && !d.Packing.Running }, 5*time.Second, 5*time.Millisecond)
		d := s.games.Dashboard()
		require.Empty(t, d.Failure)
		require.Empty(t, d.Packing.Failure)
	}
	require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}))
	wait()
	post := func(body string, code int) {
		req := httptest.NewRequest("POST", url, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, code, res.StatusCode)
		wait()
	}
	// Removed copy jobs cannot start a conversion or change originals.
	post(`{"action":"start","source":"library","system":"nes"}`, 400)
	require.NoFileExists(t, filepath.Join(root, "NES/A.tpak"))
	require.FileExists(t, filepath.Join(root, "NES/A.nes"))
	post(`{"action":"manage","system":"*"}`, 400)
	post(`{"action":"manage","confirmed":true}`, 400)
	post(`{"action":"manage","system":"nes","confirmed":true}`, 400)
	revision := func() string { return s.games.Dashboard().PackingRevision }
	before := revision()
	post(`{"action":"manage","system":"nes","confirmed":true,"revision":"`+before+`"}`, 200)
	require.FileExists(t, filepath.Join(root, "NES/A.tpak"))
	require.FileExists(t, filepath.Join(root, "SNES/B.sfc"))
	post(`{"action":"manage","system":"*","confirmed":true,"revision":"`+before+`"}`, 400)
	require.FileExists(t, filepath.Join(root, "SNES/B.sfc"))
	post(`{"action":"manage","system":"*","confirmed":true,"revision":"`+revision()+`"}`, 200)
	require.FileExists(t, filepath.Join(root, "SNES/B.tpak"))
	res, err := app.Test(httptest.NewRequest("GET", url+"?system=nes", nil))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	var items testAPIResponse[[]gamelibrary.ManagedItem]
	require.NoError(t, json.NewDecoder(res.Body).Decode(&items))
	require.Len(t, items.Data, 2)
	require.True(t, items.Data[0].Backup)
	require.True(t, items.Data[1].Backup)
	require.Equal(t, "C.nes", items.Data[1].Name)
	cBackup := filepath.Join(root, ".TaterPak-Backups", "NES/C.nes")
	discard := `"action":"discard","system":"nes","revision":"` + revision() + `","id":"` + items.Data[1].ID + `"`
	post(`{`+discard+`}`, 400)
	require.FileExists(t, cBackup)
	post(`{`+discard+`,"confirmed":true}`, 200)
	require.NoFileExists(t, cBackup)
	require.FileExists(t, filepath.Join(root, "NES/C.tpak"))
	post(`{"action":"restore","system":"nes","revision":"`+revision()+`","confirmed":true,"backupsOnly":true}`, 200)
	require.FileExists(t, filepath.Join(root, "NES/A.nes"))
	require.NoFileExists(t, filepath.Join(root, "NES/A.tpak"))
	require.NoFileExists(t, filepath.Join(root, "NES/C.nes"))
	require.FileExists(t, filepath.Join(root, "NES/C.tpak"))
	require.FileExists(t, filepath.Join(root, "SNES/B.tpak"))
	post(`{"action":"restore","system":"nes","revision":"`+revision()+`","confirmed":true}`, 200)
	require.FileExists(t, filepath.Join(root, "NES/C.nes"))
	require.NoFileExists(t, filepath.Join(root, "NES/C.tpak"))
}
