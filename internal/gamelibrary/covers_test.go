package gamelibrary

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (fn fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestGameCovers(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/My & Test (USA).nes", "test")
	idx, err := Scan(Settings{Root: root})
	if err != nil || len(idx.covers) != 0 {
		t.Fatal("unexpected online artwork", err)
	}
	idx, err = Scan(Settings{Root: root, OnlineCovers: true})
	if err != nil || len(idx.covers) != 1 {
		t.Fatal(err)
	}
	id := strings.Split(idx.Catalog.Games[0].Art, "-")[0]
	original := thumbnailClient
	defer func() { thumbnailClient = original }()
	calls := 0
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.URL.Host != "raw.githubusercontent.com" || !strings.HasSuffix(r.URL.Path, "/Named_Boxarts/My _ Test (USA).png") {
			t.Fatal(r)
		}
		return coverResponse(testPNG(t)), nil
	})}
	for range 2 {
		f, meta, err := idx.Cover(context.Background(), dir, id)
		if err != nil || meta.Size <= 0 {
			t.Fatal(err)
		}
		f.Close()
	}
	if calls != 2 || idx.artwork.snapshot().Found != 1 {
		t.Fatal("preview requests should count once per game")
	}
	assertMissing(t, filepath.Join(dir, "covers", id+".png"))
	assertMissing(t, filepath.Join(root, "NES", "Tater Tube"))
	fixture(t, root, "NES/My & Test (USA).png", "local artwork")
	idx, err = Scan(Settings{Root: root, OnlineCovers: true})
	if err != nil || len(idx.covers) != 0 || idx.Catalog.Games[0].Art == "" {
		t.Fatal("did not prefer local cover")
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSwitchCoverUsesBaseTitleID(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	base := "Switch/nsp/base/Example [01007EF00011E000][v0].nsp"
	update := "Switch/nsp/updates/Example [01007EF00011E800][v65536].nsp"
	fixture(t, root, base, "base")
	fixture(t, root, update, "update")
	cfg := Settings{Root: root, OnlineCovers: true, SaveCovers: true}
	idx, err := Scan(cfg)
	require.NoError(t, err)
	require.Len(t, idx.covers, 1)
	var game Game
	for _, candidate := range idx.Catalog.Games {
		if SwitchBaseGame(candidate) {
			game = candidate
		}
	}
	require.NotEmpty(t, game.Art)
	require.True(t, strings.HasSuffix(game.Art, "-"+switchCoverVersion))
	id := strings.SplitN(game.Art, "-", 2)[0]
	require.Equal(t, "https://api.nlib.cc/nx/01007EF00011E000/icon/256", idx.covers[id].endpoint)

	var jpegData bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "api.nlib.cc", r.URL.Host)
		return coverResponse(jpegData.Bytes()), nil
	})}
	cover, _, err := idx.Cover(t.Context(), dir, id)
	require.NoError(t, err)
	defer cover.Close()
	data, err := io.ReadAll(cover)
	require.NoError(t, err)
	_, err = png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, "Switch", "Tater Tube", "covers", "nsp", "base", "Example [01007EF00011E000][v0].png"))
	require.NoError(t, idx.readRecords(t.Context(), dir, nil, nil))
	idx.saveCatalog(dir, idx.prepareCatalog())
	restored := loadCatalog(dir, cfg)
	require.NotNil(t, restored)
	require.Equal(t, idx.covers[id].endpoint, restored.covers[id].endpoint)
}

func TestOriginalXboxCoverUsesTitleIDAndFilenameFallback(t *testing.T) {
	idx := &Index{covers: map[string]coverSource{}}
	game := Game{System: "xbox", Title: "Crimson Skies: High Road to Revenge", XboxTitleID: 0x4D530021}
	rel := "Xbox/Crimson Skies - H.R.T.R (USA).cso"
	idx.onlineCover(&game, "Xbox", rel)
	id := strings.SplitN(game.Art, "-", 2)[0]
	source := idx.covers[id]
	require.Equal(t, xboxCoverVersion, source.version)
	require.Equal(t, "https://raw.githubusercontent.com/xemu-project/xdb/main/titles/MS/033/cover_front.jpg", source.endpoint)
	require.Contains(t, source.fallback, "Crimson%20Skies%20-%20H.R.T.R%20%28USA%29.png")
	require.Equal(t, libretroCoverVersion, source.fallbackVersion)
	require.Empty(t, xboxCoverURL(0xFFFF0002))

	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "raw.githubusercontent.com" && strings.Contains(r.URL.Path, "xemu-project") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		return coverResponse(testPNG(t)), nil
	})}
	cover, _, err := idx.Cover(t.Context(), t.TempDir(), id)
	require.NoError(t, err)
	require.NoError(t, cover.Close())
}

func TestOriginalXboxScanMatchesAbbreviatedDiscByCertificate(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	const rel = "Xbox/Crimson Skies - H.R.T.R (USA).iso"
	const sector = 2048
	image := make([]byte, 36*sector)
	header := image[32*sector:]
	copy(header, "MICROSOFT*XBOX*MEDIA")
	copy(header[2028:], "MICROSOFT*XBOX*MEDIA")
	binary.LittleEndian.PutUint32(header[20:], 33)
	binary.LittleEndian.PutUint32(header[24:], 32)
	entry := image[33*sector:]
	binary.LittleEndian.PutUint32(entry[4:], 34)
	binary.LittleEndian.PutUint32(entry[8:], 0x200)
	entry[13] = byte(len("default.xbe"))
	copy(entry[14:], "default.xbe")
	xbe := image[34*sector:]
	copy(xbe, "XBEH")
	binary.LittleEndian.PutUint32(xbe[0x104:], 0x10000)
	binary.LittleEndian.PutUint32(xbe[0x118:], 0x10180)
	binary.LittleEndian.PutUint32(xbe[0x188:], 0x4D530021)
	fixture(t, root, rel, string(image))
	cfg := Settings{Root: root, OnlineCovers: true}
	idx, err := Scan(cfg)
	require.NoError(t, err)
	require.Len(t, idx.Catalog.Games, 1)
	game := idx.Catalog.Games[0]
	require.Equal(t, uint32(0x4D530021), game.XboxTitleID)
	require.True(t, strings.HasSuffix(game.Art, "-"+xboxCoverVersion))
	id := strings.SplitN(game.Art, "-", 2)[0]
	require.Contains(t, idx.covers[id].endpoint, "/titles/MS/033/cover_front.jpg")
	require.NoError(t, idx.readRecords(t.Context(), dir, nil, nil))
	idx.saveCatalog(dir, idx.prepareCatalog())
	require.NoError(t, os.Rename(filepath.Join(root, rel), filepath.Join(root, rel)+".offline"))
	restored := loadCatalog(dir, cfg)
	require.NotNil(t, restored)
	require.Equal(t, idx.covers, restored.covers)
}

func coverResponse(data []byte) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}
}

func assertMissing(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, got %v", name, err)
	}
}

func TestCoversPerSystem(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	roms := map[string]string{
		"NES/A & B.nes":               "NES/Tater Tube/covers/A & B.png",
		"Nintendo/SNES/A & B.sfc":     "Nintendo/SNES/Tater Tube/covers/A & B.png",
		"Nintendo/SNES/RPG/A & B.sfc": "Nintendo/SNES/Tater Tube/covers/RPG/A & B.png",
		"Custom/USA/A & B.zip":        "Custom/Tater Tube/covers/USA/A & B.png",
	}
	for rom := range roms {
		fixture(t, root, rom, "rom")
	}
	// An old generated cover must neither replace nor suppress a normal download.
	legacy := "NES/Tater Pixel/A & B.png"
	fixture(t, root, legacy, "old image")
	cfg := Settings{Root: root, OnlineCovers: true, SaveCovers: true, Mappings: map[string]string{"Custom": "nes"}}
	idx, err := Scan(cfg)
	if err != nil || len(idx.covers) != 2 || len(idx.Catalog.Games) != len(roms) {
		t.Fatal("expected two shared online lookups", err)
	}
	data := testPNG(t)
	original := thumbnailClient
	defer func() { thumbnailClient = original }()
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		return coverResponse(data), nil
	})}
	for id := range idx.covers {
		f, _, err := idx.Cover(t.Context(), dir, id)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	for _, dest := range roms {
		got, err := os.ReadFile(filepath.Join(root, dest))
		if err != nil || !bytes.Equal(data, got) {
			t.Fatalf("wrong cover at %s: %v", dest, err)
		}
	}
	assertMissing(t, filepath.Join(root, "Tater Tube"))
	assertMissing(t, filepath.Join(root, "NES", "images"))
	if got, err := os.ReadFile(filepath.Join(root, legacy)); err != nil || string(got) != "old image" {
		t.Fatal("existing generated cover changed", err)
	}
	// A user's preferred artwork should still take priority after a download.
	fixture(t, root, "NES/images/A & B.png", "user art")
	cfg.OnlineCovers, cfg.SaveCovers = false, false
	idx, err = Scan(cfg)
	if err != nil || len(idx.Catalog.Games) != len(roms) || len(idx.covers) != 0 {
		t.Fatal("offline scan", err)
	}
	for _, g := range idx.Catalog.Games {
		id, _, _ := strings.Cut(g.Art, "-")
		f, _, err := idx.Open(id)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(f)
		f.Close()
		want := data
		if idx.files[g.Files[0].ID].rel == "NES/A & B.nes" {
			want = []byte("user art")
		}
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(g, err)
		}
	}
}

func TestSaveCachedCovers(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	for _, name := range []string{"NES", "SNES", "GB", "GBA", "GBC", "N64"} {
		fixture(t, root, name+"/Game.zip", "game")
	}
	cfg := Settings{Root: root, OnlineCovers: true}
	idx, err := Scan(cfg)
	if err != nil || len(idx.covers) != 6 {
		t.Fatalf("expected six lookups: %v", err)
	}
	data := testPNG(t)
	for id, src := range idx.covers {
		content := string(data)
		if strings.Contains(src.endpoint, "Nintendo_64/") {
			content = "invalid"
		}
		fixture(t, dir, "covers/"+id+".png", content)
	}
	fixture(t, root, "SNES/Tater Tube", "unwritable folder")
	fixture(t, root, "GB/images/other.png", "keep")
	if err := os.Symlink("images", filepath.Join(root, "GB", "Tater Tube")); err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "GBA/covers/Game.jpg", "my art")
	// An existing empty file isn't indexed, but is still owned by the user.
	fixture(t, root, "GBC/Tater Tube/covers/Game.png", "")
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	})}
	cfg.SaveCovers = true
	var l Library
	if !l.Start(dir, &cfg) {
		t.Fatal("did not start")
	}
	for range 500 {
		if status := l.Dashboard(); !status.Running && !status.Covers.Downloading {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if d := l.Dashboard(); d.Running || d.Covers.Downloading || d.Failure != "" || !d.Settings.SaveCovers {
		t.Fatal(d)
	}
	got, err := os.ReadFile(filepath.Join(root, "NES/Tater Tube/covers/Game.png"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("cache import", err)
	}
	for _, name := range []string{"GB/images/covers", "GBA/Tater Tube", "N64/Tater Tube"} {
		assertMissing(t, filepath.Join(root, name))
	}
	if st, err := os.Stat(filepath.Join(root, "GBC/Tater Tube/covers/Game.png")); err != nil || st.Size() != 0 {
		t.Fatal("overwrote an existing file", err)
	}
	idx, _ = l.Snapshot()
	for _, g := range idx.Catalog.Games {
		if g.System != "snes" {
			continue
		}
		id, _, _ := strings.Cut(g.Art, "-")
		f, _, err := idx.Cover(t.Context(), dir, id)
		if err == nil || f != nil || !strings.Contains(err.Error(), "not writable") {
			t.Fatal("a blocked save must not serve the cached cover", err)
		}
		if d := l.Dashboard().Covers; d.Failed != 3 || d.Local != 1 || d.Found != 1 || d.Error == "" {
			t.Fatal(d)
		}
		// Restore write access after the scan. A cache hit should now
		// fill the missing folder and still stream the complete PNG.
		if err := os.Remove(filepath.Join(root, "SNES/Tater Tube")); err != nil {
			t.Fatal(err)
		}
		f, _, err = idx.Cover(t.Context(), dir, id)
		if err != nil {
			t.Fatal(err)
		}
		got, err = io.ReadAll(f)
		f.Close()
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal("player stream changed", err)
		}
	}
	got, err = os.ReadFile(filepath.Join(root, "SNES/Tater Tube/covers/Game.png"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("cache retry", err)
	}
	if d := l.Dashboard().Covers; d.Failed != 2 || d.Found != 2 {
		t.Fatal(d)
	}
}

func TestGameScanDownloadsAllMissingCoversInBackground(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	for _, name := range []string{"One", "Two", "Three", "Personal"} {
		fixture(t, root, "NES/"+name+".nes", "game")
	}
	fixture(t, root, "NES/Personal.png", "my own artwork")
	cfg := Settings{Root: root, OnlineCovers: true, SaveCovers: true, Automatic: true}

	ctx, cancel := context.WithCancel(t.Context())
	lib := &Library{}
	original := thumbnailClient
	t.Cleanup(func() {
		cancel()
		require.Eventually(t, func() bool {
			status := lib.Dashboard()
			return !status.Running && !status.Covers.Downloading
		}, 4*time.Second, 5*time.Millisecond)
		thumbnailClient = original
	})
	lookupStarted := make(chan struct{}, 4)
	release := make(chan struct{})
	data := testPNG(t)
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		lookupStarted <- struct{}{}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-release:
		}
		if strings.HasSuffix(r.URL.Path, "/Three.png") {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		return coverResponse(data), nil
	})}
	require.True(t, lib.StartManual(ctx, dir, &cfg))
	select {
	case <-lookupStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("no background lookup started")
	}
	current, _ := lib.Snapshot()
	require.NotNil(t, current)
	require.Len(t, current.Catalog.Games, 4)
	require.False(t, lib.Dashboard().Running)
	require.True(t, lib.Dashboard().Covers.Downloading)
	// A periodic scan must leave the in-progress pass alone.
	require.True(t, lib.StartBackground(ctx, dir, func() bool { return true }))
	close(release)
	require.Eventually(t, func() bool { return !lib.Dashboard().Covers.Downloading }, 2*time.Second, 5*time.Millisecond)
	status := lib.Dashboard().Covers
	require.Equal(t, 2, status.Found)
	require.Equal(t, 1, status.Missing)
	require.Equal(t, 1, status.Local)
	require.Len(t, lookupStarted, 2)
	for _, name := range []string{"One", "Two"} {
		saved, err := os.ReadFile(filepath.Join(root, "NES/Tater Tube/covers", name+".png"))
		require.NoError(t, err)
		require.Equal(t, data, saved)
	}
	assertMissing(t, filepath.Join(root, "NES/Tater Tube/covers/Three.png"))
	assertMissing(t, filepath.Join(root, "NES/Tater Tube/covers/Personal.png"))

	// Later automatic scans reuse saved art and remember provider misses.
	fixture(t, root, "NES/New.nes", "game")
	require.True(t, lib.StartBackground(ctx, dir, nil))
	require.Eventually(t, func() bool {
		status := lib.Dashboard()
		return !status.Running && !status.Covers.Downloading
	}, 2*time.Second, 5*time.Millisecond)
	status = lib.Dashboard().Covers
	require.Equal(t, 3, status.Local)
	require.Equal(t, 1, status.Missing)
	require.Equal(t, 1, status.Found)
	require.Len(t, lookupStarted, 3)
}

func TestCoverDownloadProgressAndWriteRecovery(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/Game.nes", "rom")
	fixture(t, root, "NES/Extra/Game.nes", "rom")
	fixture(t, root, "NES/Tater Tube/covers/Extra", "blocked")
	cfg := Settings{Root: root, OnlineCovers: true, SaveCovers: true}
	idx, err := Scan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	lib := Library{idx: idx}
	id, _, _ := strings.Cut(idx.Catalog.Games[0].Art, "-")
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	requests := 0
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		requests++
		if s := lib.Dashboard().Covers; s.Active != 1 || s.Current != "Game" || s.Eligible != 2 {
			t.Fatalf("lookup in progress: %+v", s)
		}
		return coverResponse(testPNG(t)), nil
	})}
	f, _, err := idx.Cover(t.Context(), dir, id)
	if err == nil || f != nil {
		t.Fatal("expected partial save failure")
	}
	if s := lib.Dashboard().Covers; s.Active != 0 || s.Found != 1 || s.Failed != 1 || s.Missing != 0 || !strings.Contains(s.Error, "not writable") {
		t.Fatal(s)
	}
	assertMissing(t, filepath.Join(dir, "covers", id+".png"))
	if err := os.Remove(filepath.Join(root, "NES/Tater Tube/covers/Extra")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f, _, err := idx.Cover(t.Context(), dir, id)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if s := lib.Dashboard().Covers; s.Found != 2 || s.Failed != 0 || s.Error != "" || s.LastFound != "Game" || requests != 1 {
		t.Fatal(s, requests)
	}
	again, err := Scan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s := again.artwork.snapshot(); s.Local != 2 || s.Eligible != 0 {
		t.Fatal(s)
	}
}

func TestCoverProviderResults(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/Game.nes", "rom")
	idx, err := Scan(Settings{Root: root, OnlineCovers: true, SaveCovers: true})
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := strings.Cut(idx.Catalog.Games[0].Art, "-")
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	requests := 0
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
		requests++
		status := http.StatusServiceUnavailable
		if requests == 2 {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})}
	for n := 0; n < 3; n++ {
		_, _, err := idx.Cover(t.Context(), dir, id)
		s := idx.artwork.snapshot()
		if err == nil || s.Active != 0 || s.Found != 0 || s.Error != "" || s.Failed+s.Missing != 1 || (s.Failed == 1) != (n == 0) {
			t.Fatal(s, err)
		}
	}
	if requests != 2 {
		t.Fatal("expected 404 to be remembered")
	}
	assertMissing(t, filepath.Join(dir, "covers", id+".png"))
	assertMissing(t, filepath.Join(root, "NES/Tater Tube"))
}
