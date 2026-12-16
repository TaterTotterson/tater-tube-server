package gamelibrary

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSystemFoldersGroupGameDirectories(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "3do/Adventure/Adventure.cue", "FILE \"Track 01.bin\" BINARY\n")
	fixture(t, root, "3do/Adventure/Track 01.bin", "track")
	fixture(t, root, "3do/Doom/DOOM.chd", "disc")
	fixture(t, root, "3do/Adventure/Adventure.png", "cover")
	fixture(t, root, "3do/More/Racer/Disc 1.iso", "disc")
	fixture(t, root, "Nintendo/N64/USA/A.z64", "cart")
	fixture(t, root, "Nintendo/SNES/B.sfc", "cart")
	fixture(t, root, "Sony/PSX/RPG/Disc.chd", "disc")
	fixture(t, root, "Mystery console/Game A/Game A.chd", "disc")
	fixture(t, root, "Mystery console/Game B/Discs/Game B.chd", "disc")

	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	want := []Folder{
		{"3do", "3do", 4},
		{"Mystery console", "", 2},
		{"Nintendo/N64", "n64", 1},
		{"Nintendo/SNES", "snes", 1},
		{"Sony/PSX", "psx", 1},
	}
	if !slices.Equal(idx.Folders, want) {
		t.Fatalf("expected one match per system, got %+v", idx.Folders)
	}
	if len(idx.Catalog.Games) != 6 || idx.Skipped != 2 {
		t.Fatalf("games %d, skipped %d", len(idx.Catalog.Games), idx.Skipped)
	}
	var dirs []string
	for _, g := range idx.Catalog.Games {
		if g.System != "3do" {
			continue
		}
		dirs = append(dirs, g.Folder)
		if g.Folder == "Adventure" && (g.Art == "" || len(g.Files) != 2 || g.Files[0].Name != "Adventure.cue" || g.Files[1].Name != "Track 01.bin") {
			t.Fatalf("3DO disc lost its track: %+v", g)
		}
	}
	if !slices.Equal(dirs, []string{"Adventure", "Doom", "More/Racer"}) {
		t.Fatalf("wrong game folders: %v", dirs)
	}
	mapped, err := Scan(Settings{Root: root, Mappings: map[string]string{"Mystery console": "psx"}})
	if err != nil || len(mapped.Catalog.Games) != 8 || len(mapped.Folders) != len(want) {
		t.Fatalf("one mapping must include both games: %v %+v", err, mapped)
	}
}

func TestSystemFolderRootAndOverrides(t *testing.T) {
	root := filepath.Join(t.TempDir(), "The 3DO Company - 3DO")
	fixture(t, root, "Doom/Doom.chd", "disc")
	fixture(t, root, "Spare/Other.zip", "cart")
	fixture(t, root, "Ignore/Disc.iso", "disc")
	fixture(t, root, "Custom/Quake/Game.iso", "disc")
	cfg := Settings{Root: root, Mappings: map[string]string{"Doom": "", "Spare": "nes", "Ignore": "ignore", "Custom": "3do"}}
	idx, err := Scan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := []Folder{{".", "3do", 1}, {"Custom", "", 1}, {"Ignore", "", 0}, {"Spare", "", 1}}
	if !slices.Equal(idx.Folders, want) || len(idx.Catalog.Games) != 3 || idx.Skipped != 0 {
		t.Fatalf("root or overrides not respected: %+v", idx.Folders)
	}
	for _, g := range idx.Catalog.Games {
		if g.Title == "Doom" && (g.Folder != "Doom" || g.System != "3do") {
			t.Fatal(g)
		}
		if g.Title == "Other" && g.System != "nes" {
			t.Fatal(g)
		}
		if g.Title == "Game" && (g.Folder != "Quake" || g.System != "3do") {
			t.Fatal(g)
		}
	}
}

func TestCustomSystemGroupsPreserveDistinctFormats(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "Cartridges/Blue/One.nes", "rom")
	fixture(t, root, "Cartridges/Green/Two.gba", "rom")
	fixture(t, root, "My handheld/Game A/Three.gba", "rom")
	fixture(t, root, "My handheld/Game B/Four.gba", "rom")
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	want := []Folder{{"Cartridges/Blue", "nes", 1}, {"Cartridges/Green", "gba", 1}, {"My handheld", "gba", 2}}
	if !slices.Equal(idx.Folders, want) || len(idx.Catalog.Games) != 4 {
		t.Fatalf("incorrect inferred systems: %+v", idx.Folders)
	}
}

func TestDreamcastTrackSets(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "DC/Good/Playlist.m3u", "Disc.gdi\nDisc 2.cdi\n")
	fixture(t, root, "DC/Good/Disc.gdi", "2\n1 0 4 2352 \"Track 01.bin\" 0\n2 450 0 2352 tracks/audio.raw 0\n")
	fixture(t, root, "DC/Good/Track 01.bin", "track")
	fixture(t, root, "DC/Good/tracks/audio.raw", "music")
	fixture(t, root, "DC/Good/Disc 2.cdi", "disc")
	for name, data := range map[string]string{
		"missing":   "1\n1 0 4 2352 missing.bin 0\n",
		"escape":    "1\n1 0 4 2352 \"../Good/Track 01.bin\" 0\n",
		"short":     "2\n1 0 4 2352 data.bin 0\n",
		"malformed": "1\nbad row\n",
	} {
		fixture(t, root, "DC/Bad/"+name+".gdi", data)
	}
	fixture(t, root, "DC/Bad/data.bin", "track")
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Catalog.Games) != 1 {
		t.Fatalf("expected a single game, got %+v", idx.Catalog.Games)
	}
	g := idx.Catalog.Games[0]
	if g.System != "dreamcast" || len(g.Files) != 5 || g.Files[0].Name != "Playlist.m3u" || g.Files[4].Name != "tracks/audio.raw" {
		t.Fatalf("incomplete Dreamcast game: %+v", g)
	}
}

func TestExtendedSystems(t *testing.T) {
	root, bios := t.TempDir(), t.TempDir()
	tests := map[string]string{
		"Panasonic 3DO/Subfolder/Test.iso":        "3do",
		"Commodore Amiga/Subfolder/Test.adf":      "amiga",
		"CPC/Subfolder/Test.dsk":                  "amstradcpc",
		"Atari 800/Subfolder/Test.atr":            "atari800",
		"Atari ST/Subfolder/Test.st":              "atarist",
		"Atari Jaguar/Subfolder/Test.j64":         "jaguar",
		"C64/Subfolder/Test.d64":                  "c64",
		"Sega Dreamcast/Subfolder/Test.cdi":       "dreamcast",
		"NeoCD/Subfolder/Test.chd":                "neogeocd",
		"Nintendo DS/Subfolder/Test.nds":          "nds",
		"TurboGrafx-CD/Subfolder/Test.chd":        "pcecd",
		"PC-FX/Subfolder/Test.chd":                "pcfx",
		"Saturn/Subfolder/Test.chd":               "saturn",
		"PlayStation Portable/Subfolder/Test.cso": "psp",
		"ZX Spectrum/Subfolder/Test.tzx":          "zxspectrum",
	}
	for name := range tests {
		fixture(t, root, name, "rom")
	}
	for _, name := range []string{"3DO/panafz1.bin", "PC Engine CD/syscard3.pce", "Dreamcast/dc/dc_boot.bin", "NeoCD/000-lo.lo", "Amiga/kick34005.A500", "Neo Geo CD/neocd/neocd.bin"} {
		fixture(t, bios, name, "bios")
	}
	idx, err := Scan(Settings{Root: root, BIOS: bios})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Catalog.Games) != len(tests) || len(idx.Folders) != len(tests) {
		t.Fatalf("missing systems: %+v", idx.Folders)
	}
	for _, g := range idx.Catalog.Games {
		rel := idx.files[g.Files[0].ID].rel
		if g.System != tests[rel] || g.Folder != "Subfolder" || coverSystems[g.System] == "" {
			t.Errorf("wrong system for %q: %+v", rel, g)
		}
	}
	for name, id := range map[string]string{"panafz1.bin": "3do", "syscard3.pce": "pcecd", "dc/dc_boot.bin": "dreamcast", "neocd/000-lo.lo": "neogeocd", "neocd/neocd.bin": "neogeocd", "kick34005.A500": "amiga"} {
		if !slices.ContainsFunc(idx.Catalog.BIOS[id], func(f File) bool { return f.Name == name }) {
			t.Errorf("missing BIOS %s/%s", id, name)
		}
	}
}
