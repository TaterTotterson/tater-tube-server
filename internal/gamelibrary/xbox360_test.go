package gamelibrary

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestManagedXbox360GoD(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	for _, mode := range []string{"keep-backup", "archive-only"} {
		t.Run(mode, func(t *testing.T) {
			root, dir := t.TempDir(), t.TempDir()
			const headerPath = "xbox360/Test Disc/00007000/12345678ABCD"
			const isoPath = "xbox360/Unpacked Disc.iso"
			data := []string{strings.Repeat("synthetic disc", 8000), "last part"}
			header := make([]byte, 0xb000)
			copy(header, "LIVE")
			binary.BigEndian.PutUint32(header[0x340:], 0xad0e)
			binary.BigEndian.PutUint32(header[0x344:], 0x7000)
			binary.BigEndian.PutUint32(header[0x360:], 0x1020abcd)
			binary.BigEndian.PutUint32(header[0x39d:], 2)
			binary.BigEndian.PutUint64(header[0x3a1:], uint64(len(data[0])+len(data[1])))
			members := []struct{ path, data string }{
				{headerPath, string(header)},
				{headerPath + ".data/Data0000", data[0]},
				{headerPath + ".data/Data0001", data[1]},
			}
			for _, m := range members {
				fixture(t, root, m.path, m.data)
			}
			fixture(t, root, isoPath, "ISO remains available in the library")
			var lib Library
			defer lib.Paks.Close()
			cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast", DeleteOriginals: mode == "archive-only"}}
			require.True(t, lib.Start(dir, &cfg))
			d := settle(t, &lib)
			idx, _ := lib.Snapshot()
			items := idx.ManagedItems("xbox360")
			require.Len(t, items, 2)
			var gameID string
			for _, item := range items {
				if item.Files > 1 {
					require.True(t, item.Eligible)
					gameID = item.ID
				}
			}
			require.NotEmpty(t, gameID)
			require.NoError(t, lib.Manage(t.Context(), dir, ManagementRequest{
				Action: "manage", System: "xbox360", ID: gameID, Revision: d.PackingRevision, DeleteOriginals: cfg.TaterPak.DeleteOriginals,
			}))
			d = settle(t, &lib)
			require.Empty(t, d.Packing.Failure)
			require.Equal(t, 1, d.Packing.Packed)
			require.FileExists(t, filepath.Join(root, isoPath))
			require.NoFileExists(t, filepath.Join(root, targetName(isoPath)))

			var restarted Library
			defer restarted.Paks.Close()
			require.True(t, restarted.Start(dir, &cfg))
			d = settle(t, &restarted)
			idx, _ = restarted.Snapshot()
			game := idx.Xbox360GoD(gameID)
			require.Len(t, game, len(members))
			downloads := idx.DownloadGoDArchives(gameID)
			require.Len(t, downloads, len(members))
			for i, m := range members {
				require.NoFileExists(t, filepath.Join(root, m.path))
				require.FileExists(t, filepath.Join(root, targetName(m.path)))
				if cfg.TaterPak.DeleteOriginals {
					require.NoFileExists(t, filepath.Join(root, backupDir, m.path))
				} else {
					require.FileExists(t, filepath.Join(root, backupDir, m.path))
				}
				require.Equal(t, targetName(game[i].Name), downloads[i].Name)
				handle, _, err := idx.OpenConsoleFile(t.Context(), game[i].ID, &restarted.Paks)
				require.NoError(t, err)
				result, err := io.ReadAll(handle)
				require.NoError(t, handle.Close())
				require.NoError(t, err)
				require.Equal(t, m.data, string(result))
			}
			require.NoError(t, restarted.Manage(t.Context(), dir, ManagementRequest{
				Action: "restore", System: "xbox360", ID: gameID, Revision: d.PackingRevision,
			}))
			d = settle(t, &restarted)
			require.Empty(t, d.Packing.Failure)
			require.Equal(t, 1, d.Packing.Packed)
			for _, m := range members {
				raw, err := os.ReadFile(filepath.Join(root, m.path))
				require.NoError(t, err)
				require.Equal(t, m.data, string(raw))
				require.NoFileExists(t, filepath.Join(root, targetName(m.path)))
			}
		})
	}
}

func TestXbox360PackageSets(t *testing.T) {
	root := t.TempDir()
	header := func(kind, count uint32, size uint64) string {
		b := make([]byte, 0xb000)
		copy(b, "LIVE")
		binary.BigEndian.PutUint32(b[0x340:], 0xad0e)
		binary.BigEndian.PutUint32(b[0x344:], kind)
		binary.BigEndian.PutUint32(b[0x39d:], count)
		binary.BigEndian.PutUint64(b[0x3a1:], size)
		return string(b)
	}
	const disc = "microsoft/xbox360/games/retail/Test Disc [1234ABCD]/00007000/ABCDEF01"
	const arcade = "microsoft/xbox360/games/arcade/Test Arcade [ABCD1234]/000D0000/AA0123456789"
	fixture(t, root, disc, header(0x7000, 2, 8))
	fixture(t, root, disc+".data/Data0000", "part")
	fixture(t, root, disc+".data/Data0001", "two!")
	fixture(t, root, arcade, header(0xd0000, 0, 0))
	fixture(t, root, "microsoft/xbox360/addons/00000002/ABCDEF01", header(0xd0000, 0, 0))
	fixture(t, root, "microsoft/xbox360/bad/000D0000/ABCDEF02", header(0x7000, 0, 0))
	fixture(t, root, "microsoft/xbox360/missing/00007000/ABCDEF03", header(0x7000, 1, 4))
	fixture(t, root, "microsoft/xbox360/short/00007000/ABCDEF04", header(0x7000, 1, 5))
	fixture(t, root, "microsoft/xbox360/short/00007000/ABCDEF04.data/Data0000", "part")
	fixture(t, root, "microsoft/xbox360/empty/00007000/ABCDEF05", header(0x7000, 0, 0))
	cfg := Settings{Root: root}
	idx, err := Scan(cfg)
	require.NoError(t, err)
	require.Equal(t, []Folder{{"microsoft/xbox360", "xbox360", 2}}, idx.Folders)
	require.Len(t, idx.Catalog.Games, 2)
	for _, g := range idx.Catalog.Games {
		require.Equal(t, "xbox360", g.System)
		require.Empty(t, idx.manageable(g))
		switch g.Title {
		case "Test Arcade":
			require.Len(t, g.Files, 1)
		case "Test Disc":
			require.Len(t, g.Files, 3)
			require.Equal(t, "ABCDEF01.data/Data0001", g.Files[2].Name)
			f, _, err := idx.Open(g.Files[2].ID)
			require.NoError(t, err)
			require.NoError(t, f.Close())
		default:
			t.Fatalf("unexpected title %q", g.Title)
		}
	}
	// A missing part must invalidate even a cached header on a folder check.
	require.NoError(t, os.Remove(filepath.Join(root, disc+".data/Data0001")))
	delete(idx.dirs, filepath.ToSlash(filepath.Dir(disc))+"/ABCDEF01.data")
	updated, err := scanTree(t.Context(), cfg, func() error { return nil }, idx, idx.dirs)
	require.NoError(t, err)
	require.Len(t, updated.Catalog.Games, 1)
	require.Equal(t, "Test Arcade", updated.Catalog.Games[0].Title)
}
