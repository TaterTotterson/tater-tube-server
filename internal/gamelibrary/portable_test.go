package gamelibrary

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestPortableArchive(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	root, dir := t.TempDir(), t.TempDir()
	content := strings.Repeat("a synthetic cartridge", 4096)
	name := "Cart (Japan).nes"
	fixture(t, root, "NES/"+name, content)
	date := time.Unix(1234567890, 0)
	require.NoError(t, os.Chtimes(filepath.Join(root, "NES", name), date, date))
	// A cover larger than the cartridge used to wipe out the savings and skip the game.
	var art bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	require.NoError(t, encoder.Encode(&art, image.NewNRGBA(image.Rect(0, 0, 200, 200))))
	require.Greater(t, art.Len(), len(content))
	fixture(t, root, "NES/cover.png", art.String())
	fixture(t, root, "NES/gamelist.xml", `<gameList><game><path>./Cart (Japan).nes</path><name>Portable Demo</name><image>cover.png</image><releasedate>19900301</releasedate><genre>Sports</genre><developer>Example</developer><publisher>Studio</publisher><desc>Demo
with text</desc></game></gameList>`)
	cfg := Settings{Root: root}
	require.NoError(t, json.Unmarshal([]byte(`{"mode":"fast","embedArtwork":true}`), &cfg.TaterPak))
	saved, err := json.Marshal(cfg.TaterPak)
	require.NoError(t, err)
	require.JSONEq(t, `{"mode":"fast"}`, string(saved))
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	original, _ := l.Snapshot()
	before := original.Catalog.Games[0]
	require.NotEmpty(t, before.Art)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "nes", Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.Equal(t, 1, d.Packing.Packed)
	packed, _ := l.Snapshot()
	require.Equal(t, before.ID, packed.Catalog.Games[0].ID)
	require.Equal(t, before.Art, packed.Catalog.Games[0].Art)
	key, _, _ := strings.Cut(before.Art, "-")
	f, _, err := packed.Open(key)
	require.NoError(t, err)
	data, err := io.ReadAll(f)
	f.Close()
	require.NoError(t, err)
	require.Equal(t, art.Bytes(), data)
	a := packed.packed["NES/"+name]
	require.NotNil(t, a)
	require.Equal(t, date.Unix(), a.Members[0].ModifiedAt)
	require.Equal(t, ".nes", a.Members[0].OriginalExtension)
	require.Equal(t, "Nintendo Entertainment System", a.Metadata.SystemName)
	require.NotEmpty(t, a.Metadata.Writer)
	require.Positive(t, a.Metadata.PackedAt)
	require.Equal(t, int64(len(content)), a.Metadata.SourceBytes)
	blob, err := os.ReadFile(filepath.Join(root, a.Rel))
	require.NoError(t, err)
	require.Less(t, len(blob), len(content))
	require.False(t, bytes.Contains(blob, art.Bytes()[:8]))
	for _, test := range []string{"archive alone", "verified backup", "unrelated backup"} {
		t.Run(test, func(t *testing.T) {
			dst, local := t.TempDir(), t.TempDir()
			const rel = "SNES/Moved.tpak"
			fixture(t, dst, rel, string(blob))
			backup := backupDir + "/SNES/" + name
			switch test {
			case "verified backup":
				fixture(t, dst, backup, content)
			case "unrelated backup":
				fixture(t, dst, backup, strings.Repeat("x", len(content)))
			}
			var fresh Library
			defer fresh.Paks.Close()
			settings := Settings{Root: dst}
			require.True(t, fresh.Start(local, &settings))
			view := settle(t, &fresh)
			require.Equal(t, 1, view.Games)
			idx, _ := fresh.Snapshot()
			game := idx.Catalog.Games[0]
			require.Equal(t, "nes", game.System)
			require.Equal(t, "Portable Demo", game.Title)
			require.Equal(t, "Sports", game.Genre)
			require.Equal(t, "1990", game.Year)
			require.Equal(t, "Japan", game.Region)
			require.Equal(t, "Example", game.Developer)
			require.Equal(t, "Studio", game.Publisher)
			require.Equal(t, "Demo with text", game.Description)
			require.Equal(t, hash(content), game.ContentID)
			require.Equal(t, "nes", idx.Folders[0].Match)
			require.Len(t, view.Storage, 1)
			require.Equal(t, int64(len(content)), view.Storage[0].Original)
			require.Equal(t, int64(len(blob)), view.Storage[0].Compressed)
			require.Equal(t, int64(len(content)-len(blob)), view.Storage[0].LifetimeSaved)
			require.NoDirExists(t, filepath.Join(dst, ".taterpak"))
			if test == "archive alone" {
				require.NoDirExists(t, filepath.Join(dst, backupDir))
			}
			cached := loadCatalog(local, settings)
			require.NotNil(t, cached)
			for _, scan := range []*Index{idx, cached} {
				items := scan.ManagedItems("nes")
				require.Len(t, items, 1)
				require.Equal(t, test == "verified backup", items[0].Backup)
				require.Empty(t, scan.Catalog.Games[0].Art)
				download, _, err := scan.Download(t.Context(), game.Files[0].ID, &fresh.Paks)
				require.NoError(t, err)
				restored, err := io.ReadAll(download)
				download.Close()
				require.NoError(t, err)
				require.Equal(t, content, string(restored))
			}
			require.True(t, fresh.Start(local, &settings))
			require.Equal(t, view.Storage, settle(t, &fresh).Storage)
			require.NoError(t, fresh.Manage(t.Context(), local, ManagementRequest{Action: "restore", System: "nes", Revision: view.PackingRevision}))
			done := settle(t, &fresh)
			require.Empty(t, done.Packing.Failure)
			require.Equal(t, 1, done.Packing.Packed)
			restored, err := os.ReadFile(filepath.Join(dst, "SNES", name))
			require.NoError(t, err)
			require.Equal(t, content, string(restored))
			require.NoFileExists(t, filepath.Join(dst, rel))
			if test == "unrelated backup" {
				other, err := os.ReadFile(filepath.Join(dst, backup))
				require.NoError(t, err)
				require.Equal(t, strings.Repeat("x", len(content)), string(other))
			} else {
				require.NoFileExists(t, filepath.Join(dst, backup))
			}
		})
	}
}

func TestPortableSystemOverride(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	src, dst := t.TempDir(), t.TempDir()
	fixture(t, src, "Game.bin", strings.Repeat("binary", 8192))
	out, err := os.OpenRoot(dst)
	require.NoError(t, err)
	defer out.Close()
	_, _, err = taterpak.PackWithMetadata(t.Context(), src, []string{"Game.bin"}, out, taterpak.Options{Mode: "fast"}, taterpak.Metadata{System: "genesis"})
	require.NoError(t, err)
	idx, err := Scan(Settings{Root: dst})
	require.NoError(t, err)
	require.Len(t, idx.Catalog.Games, 1)
	require.Equal(t, "genesis", idx.Catalog.Games[0].System)
	idx, err = Scan(Settings{Root: dst, Mappings: map[string]string{".": "atari2600"}})
	require.NoError(t, err)
	require.Len(t, idx.Catalog.Games, 1)
	require.Equal(t, "atari2600", idx.Catalog.Games[0].System)
}

func TestPortablePair(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	source, dst, dir := t.TempDir(), t.TempDir(), t.TempDir()
	bin := strings.Repeat("disc sector", 4096)
	cue := "FILE \"Game.bin\" BINARY\n TRACK 01 MODE2/2352\n"
	fixture(t, source, "Game.cue", cue)
	fixture(t, source, "Game.bin", bin)
	out, err := os.OpenRoot(dst)
	require.NoError(t, err)
	defer out.Close()
	_, _, err = taterpak.PackWithMetadata(t.Context(), source, []string{"Game.cue", "Game.bin"}, out, taterpak.Options{Mode: "fast"}, taterpak.Metadata{System: "psx", Title: "Disc Game"})
	require.NoError(t, err)
	fixture(t, dst, backupDir+"/Game.bin", bin)
	var l Library
	defer l.Paks.Close()
	cfg := Settings{Root: dst}
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	require.Equal(t, 1, d.Games)
	require.Zero(t, d.Skipped)
	idx, _ := l.Snapshot()
	g := idx.Catalog.Games[0]
	require.Equal(t, "psx", g.System)
	require.Equal(t, "Disc Game", g.Title)
	require.Len(t, g.Files, 2)
	require.Equal(t, "Game.cue", g.Files[0].Name)
	require.Len(t, idx.ManagedItems("psx"), 1)
	require.False(t, idx.ManagedItems("psx")[0].Backup)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: "psx", Revision: d.PackingRevision}))
	done := settle(t, &l)
	require.Empty(t, done.Packing.Failure)
	require.Equal(t, 1, done.Packing.Packed)
	for name, want := range map[string]string{"Game.bin": bin, "Game.cue": cue, backupDir + "/Game.bin": bin} {
		data, err := os.ReadFile(filepath.Join(dst, name))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	require.NoFileExists(t, filepath.Join(dst, "Game.tpak"))
}
