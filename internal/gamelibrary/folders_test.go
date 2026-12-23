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

func TestMicrosoftSystemFolders(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"microsoft/xbox/iso/stellar-netiso/Disc.CsO",
		"microsoft/xbox/Disc 2.xiso",
		"microsoft/xbox/games/Disc 3.iso",
		"microsoft/xbox360/extra/Tools.zip",
		"microsoft/xbox360/games/arcade/Update.bin",
		"Collections/Mystery/Files.zip",
		"Collections/NES/Game.nes",
		"microsoft/msx2/Title.mx2",
		"microsoft/msxplus/Game.rom",
		"microsoft/msxturbor/Cart.rom",
		"sony/psp/Handheld.cso",
		"Unknown/Disc.cso",
	} {
		fixture(t, root, name, "data")
	}
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	want := []Folder{
		{"Collections/Mystery", "", 1},
		{"Collections/NES", "nes", 1},
		{"Unknown", "", 1},
		{"microsoft/msx2", "msx", 1},
		{"microsoft/msxplus", "msx", 1},
		{"microsoft/msxturbor", "msx", 1},
		{"microsoft/xbox", "xbox", 3},
		{"microsoft/xbox360", "xbox360", 0},
		{"sony/psp", "psp", 1},
	}
	if !slices.Equal(idx.Folders, want) || len(idx.Catalog.Games) != 8 || idx.Skipped != 2 {
		t.Fatalf("incorrect system groups: %+v, games %d, skipped %d", idx.Folders, len(idx.Catalog.Games), idx.Skipped)
	}
	for _, g := range idx.Catalog.Games {
		switch g.Files[0].Name {
		case "Disc.CsO":
			if g.System != "xbox" || g.Folder != "iso/stellar-netiso" || len(idx.manageable(g)) != 1 {
				t.Fatalf("wrong Xbox CSO handling: %+v", g)
			}
		case "Handheld.cso":
			if g.System != "psp" || len(idx.manageable(g)) != 0 {
				t.Fatalf("wrong PSP CSO handling: %+v", g)
			}
		}
	}
	ignored, err := Scan(Settings{Root: root, Mappings: map[string]string{"microsoft": "ignore", "Unknown": "xbox"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ignored.Catalog.Games) != 3 || !slices.Contains(ignored.Folders, Folder{"microsoft", "", 0}) ||
		!slices.ContainsFunc(ignored.Catalog.Games, func(g Game) bool { return g.System == "xbox" && g.Files[0].Name == "Disc.cso" }) {
		t.Fatalf("explicit choices not respected: %+v", ignored.Folders)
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

func TestSuperFamicomLibrary(t *testing.T) {
	root := t.TempDir()
	const snes = "nintendo/superfamicom"
	const msu = snes + "/msu1"
	for _, rel := range []string{
		"nintendo/nes/Cart.nes",
		snes + "/Standard.sfc",
		msu + "/8bit Trip MSU-1/8bit Trip.sfc",
		msu + "/8bit Water Slide MSU-1/Slide.smc",
		msu + "/8bit Water Slide MSU-1/Slide (Japan).sfc",
		msu + "/AMV - Gimme More (224x144)/Video.sfc",
		msu + "/Chrono Trigger/Chrono Trigger.sfc",
		msu + "/Chrono Trigger/extra.bin",
		msu + "/Chrono Trigger/Chrono Trigger.msu",
		msu + "/Chrono Trigger/Chrono Trigger-1.pcm",
	} {
		fixture(t, root, rel, "sample")
	}
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	want := []Folder{{"nintendo/nes", "nes", 1}, {snes, "snes", 1}, {msu, "snesmsu1", 6}}
	if !slices.Equal(idx.Folders, want) {
		t.Fatalf("expected one MSU-1 folder alongside SNES and NES, got %+v", idx.Folders)
	}
	if len(idx.Catalog.Games) != 7 {
		t.Fatalf("missing games or tracks listed separately: %+v", idx.Catalog.Games)
	}
	for _, g := range idx.Catalog.Games {
		if g.System == "nes" {
			continue
		}
		if g.Title == "Standard" && g.System == "snes" {
			continue
		}
		if g.System != "snesmsu1" || (g.Title == "Chrono Trigger" && (g.Folder != "Chrono Trigger" || len(g.Files) != 3 || g.Files[0].Name != "Chrono Trigger.sfc")) {
			t.Fatalf("incorrectly grouped game: %+v", g)
		}
	}

	idx, err = Scan(Settings{Root: root, Mappings: map[string]string{msu: "ignore"}})
	if err != nil || len(idx.Catalog.Games) != 2 {
		t.Fatalf("explicit MSU-1 ignore should preserve normal games: %v %+v", err, idx)
	}
}

func TestStandaloneSuperFamicomAliases(t *testing.T) {
	for id, aliases := range map[string][]string{
		"snes":     {"superfamicom", "Super Famicom", "Nintendo - Super Famicom", "Nintendo - Super Nintendo Entertainment System"},
		"snesmsu1": {"Super Famicom-MSU-1", "MSU-1", "msu01", "snes-msu1", "SFC MSU-1"},
	} {
		for _, name := range aliases {
			t.Run(name, func(t *testing.T) {
				root := filepath.Join(t.TempDir(), name)
				fixture(t, root, "Game/Game.sfc", "cart")
				fixture(t, root, "Doom/Example.smc", "cart")
				idx, err := Scan(Settings{Root: root})
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(idx.Folders, []Folder{{".", id, 2}}) || len(idx.Catalog.Games) != 2 {
					t.Fatalf("unexpected mappings: %+v", idx.Folders)
				}
			})
		}
	}
}

func TestMSU1Companions(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"SNES/Fantasy.sfc", "SNES/Fantasy-01.PCM", "SNES/Fantasy-10.pcm", "SNES/Fantasy-abc.pcm", "SNES/Fantasy-65536.pcm", "SNES/Different/Fantasy-2.pcm", "SNES/Fantasy Other-3.pcm", "SNES/Fantasy (USA).smc", "SNES/Fantasy (USA)-1.pcm", "SNES/Orphan.msu", "SNES/Empty-1.pcm"} {
		fixture(t, root, name, "audio")
	}
	fixture(t, root, "SNES/fantasy.MSU", "")
	fixture(t, root, "SNES/Empty.sfc", "")
	fixture(t, root, "SNES/Fantasy-2.pcm", "")
	idx, err := Scan(Settings{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Catalog.Games) != 2 {
		t.Fatal(idx.Catalog.Games)
	}
	for _, g := range idx.Catalog.Games {
		if g.Files[0].Name == "Fantasy (USA).smc" {
			if g.System != "snes" || len(g.Files) != 1 {
				t.Fatal(g)
			}
			continue
		}
		names := []string{}
		for _, f := range g.Files {
			names = append(names, f.Name)
			handle, file, err := idx.Open(f.ID)
			if err != nil {
				t.Fatal(err)
			}
			handle.Close()
			if file.Name != f.Name {
				t.Fatal(file)
			}
		}
		if g.System != "snesmsu1" || g.Files[1].Size != 0 || !slices.Equal(names, []string{"Fantasy.sfc", "Fantasy.msu", "Fantasy-1.pcm", "Fantasy-10.pcm"}) {
			t.Fatal(g)
		}
		if g.ID != hash(root+"\x00snes\x00SNES/Fantasy.sfc") {
			t.Fatal("SNES save ID changed")
		}
	}
	again, err := Scan(Settings{Root: root})
	if err != nil || again.Revision != idx.Revision {
		t.Fatalf("unstable scan %v", err)
	}
}
