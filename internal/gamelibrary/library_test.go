package gamelibrary

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestGameFolders(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"Nintendo/SFC/A.sfc", "Nintendo/N64/J.z64", "Favorites/B.zip", "Unclear/X.zip", "NES/C.nes", "Omit/Y.nes", "BIOS/Z.bin", "Loose/D.gba", "NES/images/C-image.png"} {
		fixture(t, root, p, "sample")
	}
	fixture(t, root, "NES/gamelist.xml", "<gameList><game><path>./C.nes</path><name>Example</name><genre>RPG</genre><releasedate>19991221</releasedate></game></gameList>")
	cfg := Settings{Root: root, Mappings: map[string]string{"Favorites": "nes", "Omit": "ignore"}, BIOS: t.TempDir()}
	fixture(t, cfg.BIOS, "PSX/test.bin", "bios")
	fixture(t, cfg.BIOS, "private.txt", "no")
	idx, err := Scan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Catalog.Games) != 5 || len(idx.Catalog.BIOS["psx"]) != 1 || idx.Skipped != 1 {
		t.Fatalf("bad catalog: %+v %#v", idx.Catalog, idx.Folders)
	}
	counts := map[string]int{}
	for _, g := range idx.Catalog.Games {
		counts[g.System]++
		if g.Files[0].Name == "C.nes" && (g.Title != "Example" || g.Art == "" || g.Genre != "RPG" || g.Year != "1999") {
			t.Fatal(g)
		}
	}
	if counts["nes"] != 2 || counts["snes"] != 1 || counts["n64"] != 1 || counts["gba"] != 1 {
		t.Fatal(counts)
	}
	dashboard := (&Library{idx: idx}).Dashboard()
	if dashboard.LibraryFiles != 7 || dashboard.LibraryBytes != 40 {
		t.Fatalf("expected five game files and two BIOS files (40 bytes), got %d files and %d bytes",
			dashboard.LibraryFiles, dashboard.LibraryBytes)
	}
}

func TestLibraryStorageTotalsCountSharedArchiveOnce(t *testing.T) {
	idx := &Index{
		Settings: Settings{Root: "/games"},
		files: map[string]entry{
			"first":  {root: "/games", rel: "First.nes", file: File{Size: 100}},
			"second": {root: "/games", rel: "Second.nes", file: File{Size: 200}},
		},
		cachedPaks: map[string]cachedPak{
			"First.nes":  {Rel: "collection.tpak", Stored: 80},
			"Second.nes": {Rel: "collection.tpak", Stored: 80},
		},
	}
	files, bytes := idx.libraryStorageTotals()
	if files != 1 || bytes != 80 {
		t.Fatalf("expected one stored archive of 80 bytes, got %d files and %d bytes", files, bytes)
	}
}

func TestGameBundleAndBoundaries(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "PSX/D.m3u", "disc/D.cue\n")
	fixture(t, root, "PSX/disc/D.cue", "FILE \"D 01.bin\" BINARY\n")
	fixture(t, root, "PSX/disc/D 01.bin", "track")
	fixture(t, root, "PSX/escape.cue", "FILE \"../outside.bin\" BINARY\n")
	fixture(t, root, "PSX/missing.m3u", "bad.chd")
	fixture(t, root, "outside.bin", "private")
	outside := t.TempDir()
	fixture(t, outside, "private.bin", "secret")
	if err := os.Symlink(filepath.Join(outside, "private.bin"), filepath.Join(root, "PSX", "sneaky.chd")); err != nil {
		t.Fatal(err)
	}
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Catalog.Games) != 1 || len(idx.Catalog.Games[0].Files) != 3 {
		t.Fatal(idx.Catalog)
	}
	f := idx.Catalog.Games[0].Files[2]
	if f.Name != "disc/D 01.bin" {
		t.Fatal(f)
	}
	if _, _, err := idx.Open("../outside.bin"); err == nil {
		t.Fatal("path accepted")
	}
	path := filepath.Join(root, "PSX", f.Name)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "private.bin"), path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := idx.Open(f.ID); err == nil {
		t.Fatal("escaped root")
	}
}
func TestGameSync(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	fixture(t, root, "custom/Test.zip", "sample")
	var l Library
	wait := func() {
		t.Helper()
		for range 500 {
			if !l.Dashboard().Running {
				return
			}
			time.Sleep(time.Millisecond * 5)
		}
		t.Fatal("timeout")
	}
	l.Start(dir, &Settings{Root: root, Automatic: true, Mappings: map[string]string{"custom": "nes"}})
	wait()
	idx, _ := l.Snapshot()
	if idx == nil || len(idx.Catalog.Games) != 1 {
		t.Fatal(l.Dashboard())
	}
	id := idx.Catalog.Games[0].ID
	fav := true
	for range 2 {
		a, err := l.Activity([]Event{{Game: id, Seconds: 45, ID: "example-session"}, {Game: id, Favorite: &fav, ID: "example-star"}})
		if err != nil || a[id].Seconds != 45 || !a[id].Favorite {
			t.Fatal(err, a)
		}
	}
	playSession := strings.Repeat("a", 64)
	for _, seconds := range []int64{0, 30, 30, 75, 45} {
		if err := l.RecordPlayback(id, playSession, seconds); err != nil {
			t.Fatal(err)
		}
	}
	played, err := l.Activity(nil)
	if err != nil || played[id].Seconds != 120 || played[id].Recent == 0 {
		t.Fatal(err, played)
	}
	_, rev, err := l.Blob("one", id, "sram", "new", []byte("save"), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.Blob("two", id, "sram", "new", []byte("late"), true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale save accepted")
	}
	data, v, err := l.Blob("two", id, "sram", "", nil, false)
	if err != nil || v != rev || string(data) != "save" {
		t.Fatal(err, string(data))
	}
	if _, _, err := l.Blob("one", id, "../../x", "new", []byte("bad"), true); err == nil {
		t.Fatal("invalid slot")
	}
	if _, _, err := l.Blob("one", "controller", "profile", "new", []byte("map"), true); err != nil {
		t.Fatal(err)
	}
	if data, _, _ := l.Blob("two", "controller", "profile", "", nil, false); len(data) > 0 {
		t.Fatal("exposed another player profile")
	}
	fixture(t, root, "custom/Two.zip", "sample")
	l.Start(dir, nil)
	wait()
	if l.Dashboard().Games != 2 {
		t.Fatal("rescan lost system assignments")
	}
	l.Start(dir, &Settings{Root: filepath.Join(root, "missing")})
	wait()
	if l.Dashboard().Games != 2 || l.Dashboard().Failure == "" {
		t.Fatal("failed scan replaced library")
	}
}
