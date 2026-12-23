package gamelibrary

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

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
