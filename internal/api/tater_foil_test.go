package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterfoil"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestTaterFoil(t *testing.T) {
	t.Setenv("TATERPAK_SWITCH_KEYS", "")
	root := t.TempDir()
	const native = "nintendo/switch/nsp/base/Example #1 + 2 [0123] 日本語.NSP"
	put := func(rel, data string) {
		name := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0700))
		require.NoError(t, os.WriteFile(name, []byte(data), 0600))
	}
	put(native, "0123456789")
	for _, p := range []string{"nintendo/switch/nsp/dlc/DLC.nsz", "nintendo/switch/nsp/updates/Update.xcz", "nintendo/switch/nsp/xci/Card.xci",
		"nintendo/famicom/Example.nes", "PSP/Test.cso", "Dreamcast/DC.chd", "xbox/Stellar.cso", "PSX/Disc.chd",
		"nintendo/switch/saves/hidden.nsp", "nintendo/switch/.hidden.nsp", "nintendo/switch/tin_themes/private.zip",
		".TaterPak-Backups/nintendo/switch/hidden.nsp", "nintendo/switch2/ignored.nsp"} {
		put(p, strings.Repeat("example", 1024))
	}
	require.NoError(t, os.Symlink(filepath.Join(root, native), filepath.Join(root, "nintendo/switch/link.nsp")))
	cfg := &Config{DataDir: t.TempDir(), Prefix: "/api"}
	s := &Server{config: cfg}
	defer s.games.Paks.Close()
	settings := gamelibrary.Settings{Root: root, Mappings: map[string]string{"nintendo/switch2": "ignore", "nintendo/switch": "ignore"}, TaterPak: taterpak.Options{Mode: "fast"}}
	scan := func() {
		require.True(t, s.games.Start(s.gameDir(), &settings))
		require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
		require.Empty(t, s.games.Dashboard().Failure)
	}
	scan()
	require.Zero(t, taterfoil.Counts(s.foilLibrary())["switch"])
	settings.Mappings = map[string]string{"nintendo/switch2": "ignore"}
	scan()
	require.Equal(t, map[string]int{"switch": 4, "psp": 1, "dreamcast": 1, "nes": 1}, taterfoil.Counts(s.foilLibrary()))
	for _, g := range s.foilLibrary().ManagedItems("switch") {
		require.True(t, g.Eligible)
	}

	app := fiber.New()
	app.Post("/settings", s.foilSettings)
	save := func(body, origin string, status int) []byte {
		q := httptest.NewRequest("POST", "http://tater.local/settings", strings.NewReader(body))
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Origin", origin)
		res, err := app.Test(q, 5000)
		require.NoError(t, err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, status, res.StatusCode, string(raw))
		require.NotContains(t, string(raw), "example123")
		require.NotContains(t, strings.ToLower(string(raw)), "secret")
		require.NotContains(t, strings.ToLower(string(raw)), "hash")
		return raw
	}
	const base = "http://tater.local:8080/api/tater-foil/"
	const login = `{"enabled":true,"user":"test","password":"example123","retro":true}`
	const password = "example123"
	request := func(method, target, auth, rng string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, nil)
		if auth != "" {
			r.SetBasicAuth("test", auth)
		}
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		s.TaterFoilHandler().ServeHTTP(w, r)
		require.Equal(t, status, w.Code, target)
		return w
	}
	request("GET", base+"sh.tfl", password, "", 404)
	save(login, "https://unrelated.invalid", 403)
	save(`{"enabled":true,"user":"test"}`, "", 400)
	save(login, "http://tater.local", 200)
	request("GET", base+"sh.json", "", "", 401)
	request("GET", base+"sh.tfl", "wrongpass", "", 401)
	tfl := request("GET", base+"sh.tfl", password, "", 200)
	require.True(t, bytes.HasPrefix(tfl.Body.Bytes(), []byte("TINFOIL\xfd")))
	get := func(want int) taterfoil.Catalog {
		t.Helper()
		raw := request("GET", base+"sh.json", password, "", 200).Body.Bytes()
		require.NotContains(t, string(raw), root)
		require.NotContains(t, string(raw), password)
		var cat taterfoil.Catalog
		require.NoError(t, json.Unmarshal(raw, &cat))
		require.Equal(t, want, cat.Total)
		require.Len(t, cat.Files, want)
		return cat
	}
	find := func(files []taterfoil.File, suffix string) string {
		t.Helper()
		for _, f := range files {
			require.True(t, strings.HasPrefix(f.URL, base+"files/"))
			if strings.HasSuffix(f.URL, suffix) {
				return f.URL
			}
		}
		t.Fatalf("missing %s", suffix)
		return ""
	}
	const defaultWelcome = "Welcome to Tater Foil\nTater Tube Server"
	cat := get(7)
	require.Equal(t, defaultWelcome, cat.Success)
	link := find(cat.Files, strings.ReplaceAll(url.QueryEscape(filepath.Base(native)), "+", "%20"))
	const welcome = "Welcome, friends!\nEnjoy the library."
	updated := save(`{"enabled":true,"user":"test","retro":true,"welcomeMessage":"  Welcome, friends!\r\nEnjoy the library.  "}`, "", 200)
	var dashboard testAPIResponse[struct {
		WelcomeMessage string `json:"welcomeMessage"`
	}]
	require.NoError(t, json.Unmarshal(updated, &dashboard))
	require.Equal(t, welcome, dashboard.Data.WelcomeMessage)
	require.Equal(t, welcome, get(7).Success)
	save(fmt.Sprintf(`{"enabled":true,"user":"test","retro":true,"welcomeMessage":%q}`, strings.Repeat("x", 241)), "", 400)
	save(`{"enabled":true,"user":"test","retro":true,"welcomeMessage":"Test\u0000greeting"}`, "", 400)
	require.Equal(t, welcome, get(7).Success)
	// Changing the welcome message keeps previously issued download links valid.
	require.Equal(t, "10", request("HEAD", link, "", "", 200).Header().Get("Content-Length"))
	require.Equal(t, "0123456789", request("GET", link, "", "", 200).Body.String())
	partial := request("GET", link, "", "bytes=3-6", 206)
	require.Equal(t, "3456", partial.Body.String())
	require.Equal(t, "bytes 3-6/10", partial.Header().Get("Content-Range"))
	request("GET", link, "", "bytes=15-", 416)
	request("GET", strings.Replace(link, "/Switch/", "/Nintendo/", 1), "", "", 404)
	request("GET", strings.Replace(link, ".NSP", ".xci", 1), "", "", 404)
	request("POST", link, "", "", 405)
	// A fresh process can still serve previously issued links.
	newServer := &Server{config: cfg}
	shop, err := newServer.foil.Settings(newServer.gameDir(), nil)
	require.NoError(t, err)
	require.True(t, shop.Authenticate("test", password))
	require.Equal(t, welcome, shop.WelcomeMessage())
	require.NotContains(t, link, "example123")
	if taterpak.Available() {
		require.NoError(t, s.games.Manage(t.Context(), s.gameDir(), gamelibrary.ManagementRequest{Action: "manage", System: "nes", Revision: s.games.Dashboard().PackingRevision}))
		require.Eventually(t, func() bool { return !s.games.Dashboard().Packing.Running }, 10*time.Second, time.Millisecond)
		require.EqualValues(t, 1, s.games.Dashboard().Packing.Packed)
		require.NoFileExists(t, filepath.Join(root, "nintendo/famicom/Example.nes"))
		nes := find(get(7).Files, "Example.nes")
		require.Equal(t, strings.Repeat("example", 1024), request("GET", nes, "", "", 200).Body.String())
		require.Equal(t, "ample", request("GET", nes, "", "bytes=-5", 206).Body.String())
		var cardID string
		for _, item := range s.foilLibrary().ManagedItems("switch") {
			if item.Name == "Card.xci" {
				cardID = item.ID
			}
		}
		require.NotEmpty(t, cardID)
		require.ErrorIs(t, s.games.Manage(t.Context(), s.gameDir(), gamelibrary.ManagementRequest{Action: "manage", System: "switch", ID: cardID, Revision: s.games.Dashboard().PackingRevision}), taterpak.ErrSwitchKeys)
		require.FileExists(t, filepath.Join(root, native))
		require.FileExists(t, filepath.Join(root, "nintendo/switch/nsp/xci/Card.xci"))
		require.NoFileExists(t, filepath.Join(root, "nintendo/switch/nsp/xci/Card.tpak"))
		files := get(7).Files
		for _, name := range []string{"DLC.nsz", "Update.xcz", "Card.xci"} {
			raw := find(files, name)
			require.Equal(t, strings.Repeat("example", 1024), request("GET", raw, "", "", 200).Body.String())
			require.Equal(t, "ample", request("GET", raw, "", "bytes=-5", 206).Body.String())
		}
	}
	put("nintendo/switch/homebrew/New.nsp", "new")
	scan()
	get(8)
	save(`{"enabled":true,"user":"test","retro":false}`, "", 200)
	request("GET", link, "", "", 404)
	require.Equal(t, welcome, get(5).Success)
	link = find(get(5).Files, ".NSP")
	put(native, "changed")
	request("GET", link, "", "", 404)
	another := find(get(5).Files, ".nsz")
	save(`{"enabled":false,"welcomeMessage":"Back soon"}`, "", 200)
	request("GET", another, "", "", 404)
	request("GET", base+"sh.json", password, "", 404)
	save(`{"enabled":true,"user":"test","retro":false}`, "", 200)
	request("GET", another, "", "", 404)
	require.Equal(t, "Back soon", get(5).Success)
	save(`{"enabled":true,"user":"test","retro":false,"welcomeMessage":""}`, "", 200)
	require.Equal(t, defaultWelcome, get(5).Success)
}

// Set these paths to a user-owned Switch archive and its original
// NSP to exercise the real shop URL without rebuilding a large fixture.
func TestTaterFoilSwitchPlainRange(t *testing.T) {
	archivePath := os.Getenv("TATERPAK_TEST_SWITCH_ARCHIVE")
	samplePath := os.Getenv("TATERPAK_TEST_SWITCH_SAMPLE")
	if archivePath == "" || samplePath == "" || !taterpak.Available() {
		t.Skip("set TATERPAK_TEST_SWITCH_ARCHIVE and TATERPAK_TEST_SWITCH_SAMPLE with the worker installed")
	}
	t.Setenv("TATERPAK_SWITCH_KEYS", "")
	archive, err := taterpak.Inspect(t.Context(), filepath.Dir(archivePath), filepath.Base(archivePath))
	require.NoError(t, err)
	require.Len(t, archive.Members, 1)
	require.Equal(t, "switch", archive.Members[0].Reconstruction)
	require.Equal(t, filepath.Base(samplePath), archive.Members[0].Name)

	root, err := os.MkdirTemp(filepath.Dir(archivePath), "tater-foil-range-")
	require.NoError(t, err)
	defer os.RemoveAll(root)
	packed := filepath.Join(root, "nintendo/switch/nsp/base", filepath.Base(archivePath))
	require.NoError(t, os.MkdirAll(filepath.Dir(packed), 0700))
	require.NoError(t, os.Link(archivePath, packed))

	s := &Server{config: &Config{DataDir: t.TempDir(), Prefix: "/api"}}
	defer s.games.Paks.Close()
	settings := gamelibrary.Settings{Root: root, TaterPak: taterpak.Options{Mode: "32"}}
	require.True(t, s.games.Start(s.gameDir(), &settings))
	require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 30*time.Second, 10*time.Millisecond)
	require.Empty(t, s.games.Dashboard().Failure)
	_, err = s.foil.Settings(s.gameDir(), &taterfoil.Update{
		Options:  taterfoil.Options{Enabled: true, User: "test"},
		Password: "example123",
	})
	require.NoError(t, err)

	const base = "http://tater.local:8080/api/tater-foil/"
	r := httptest.NewRequest("GET", base+"sh.json", nil)
	r.SetBasicAuth("test", "example123")
	w := httptest.NewRecorder()
	s.TaterFoilHandler().ServeHTTP(w, r)
	require.Equal(t, 200, w.Code, w.Body.String())
	var catalog taterfoil.Catalog
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &catalog))
	require.Len(t, catalog.Files, 1)
	require.Equal(t, archive.Bytes, catalog.Files[0].Size)
	require.True(t, strings.HasSuffix(catalog.Files[0].URL, url.PathEscape(filepath.Base(samplePath))))

	source, err := os.Open(samplePath)
	require.NoError(t, err)
	defer source.Close()
	spans := [][2]int64{{0, 15}, {archive.Bytes / 2, archive.Bytes/2 + 149}, {archive.Bytes - 150, archive.Bytes - 1}}
	if archive.Bytes >= archive.BlockSize+75 {
		spans = append(spans, [2]int64{archive.BlockSize - 75, archive.BlockSize + 74})
	}
	for _, span := range spans {
		want := make([]byte, span[1]-span[0]+1)
		_, err = source.ReadAt(want, span[0])
		require.NoError(t, err)
		r = httptest.NewRequest("GET", catalog.Files[0].URL, nil)
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", span[0], span[1]))
		w = httptest.NewRecorder()
		s.TaterFoilHandler().ServeHTTP(w, r)
		require.Equal(t, 206, w.Code, w.Body.String())
		require.Equal(t, want, w.Body.Bytes())
		require.Equal(t, fmt.Sprintf("bytes %d-%d/%d", span[0], span[1], archive.Bytes), w.Header().Get("Content-Range"))
	}
	server := httptest.NewServer(s.TaterFoilHandler())
	defer server.Close()
	fileURL, err := url.Parse(catalog.Files[0].URL)
	require.NoError(t, err)
	started := time.Now()
	response, err := http.Get(server.URL + fileURL.RequestURI())
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 200, response.StatusCode)
	require.Equal(t, archive.Bytes, response.ContentLength)
	digest := sha256.New()
	count, err := io.Copy(digest, response.Body)
	require.NoError(t, err)
	require.Equal(t, archive.Bytes, count)
	require.Equal(t, archive.Members[0].SHA256, fmt.Sprintf("%x", digest.Sum(nil)))
	t.Logf("full TaterFoil NSP transfer in %s", time.Since(started))
	require.Zero(t, s.games.Paks.Stats().Disk)
}
