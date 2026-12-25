package tatermount

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/stretchr/testify/require"
)

func TestXboxFileIdentityAcrossScans(t *testing.T) {
	root := t.TempDir()
	const parent = "microsoft/xbox/iso/stellar-netiso"
	const name = "Test.iso"
	folder := filepath.Join(root, parent)
	require.NoError(t, os.MkdirAll(folder, 0755))
	file := filepath.Join(folder, name)
	require.NoError(t, os.WriteFile(file, []byte("initial contents"), 0600))
	originalTime := time.Unix(1_700_000_000, 12_300_000)
	require.NoError(t, os.Chtimes(file, originalTime, originalTime))

	identity := func() (fs.StableAttr, fs.StableAttr) {
		idx, err := gamelibrary.Scan(gamelibrary.Settings{Root: root})
		require.NoError(t, err)
		entries := idx.ConsoleShares()[""]
		require.Len(t, entries, 1)
		view := newConsoleView(idx, nil, "xbox", entries)
		list, err := view.consoleListing(parent)
		require.NoError(t, err)
		disc := node{view: view, rel: parent + "/" + name, item: list.files[name]}
		directory := node{view: view, rel: parent, item: view.console["microsoft/xbox/iso"].files["stellar-netiso"]}
		var attrs fuse.Attr
		disc.attributes(&attrs)
		original, err := os.Stat(file)
		require.NoError(t, err)
		require.Equal(t, original.ModTime().UnixNano(), attrs.ModTime().UnixNano())

		listing, errno := directory.Readdir(t.Context())
		require.Zero(t, errno)
		defer listing.Close()
		require.True(t, listing.HasNext())
		first, errno := listing.Next()
		require.Zero(t, errno)
		require.Equal(t, name, first.Name)
		stable := disc.stableAttr()
		require.Equal(t, stable.Ino, first.Ino)
		return stable, directory.stableAttr()
	}

	first, directory := identity()
	second, directoryAgain := identity()
	require.Greater(t, first.Ino, uint64(1))
	require.Equal(t, first, second, "a scan must keep Samba's open disc inode and generation")
	require.Equal(t, directory, directoryAgain, "a scan must keep Samba's open directory inode and generation")
	require.NotEqual(t, first.Ino, directory.Ino)

	require.NoError(t, os.WriteFile(file, []byte("replacement contents with a new size"), 0600))
	replaced, directoryAfterReplace := identity()
	require.NotEqual(t, first.Ino, replaced.Ino)
	require.Equal(t, directory, directoryAfterReplace)
}

func TestConnectXFileIdentityTracksReplacement(t *testing.T) {
	root := t.TempDir()
	const parent = "microsoft/xbox360/Example"
	const name = "default.xex"
	const rel = parent + "/" + name
	file := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0755))
	stamp := time.Unix(1_700_000_000, 0)
	require.NoError(t, os.WriteFile(file, []byte("XEX2 first"), 0600))
	require.NoError(t, os.Chtimes(file, stamp, stamp))
	idx, err := gamelibrary.Scan(gamelibrary.Settings{Root: root, Mappings: map[string]string{parent: "xbox360"}})
	require.NoError(t, err)
	view := newConsoleView(idx, nil, "xbox360", idx.ConsoleShares()[netiso.ConnectXPath])

	lookup := func() *node {
		list, err := view.consoleListing(parent)
		require.NoError(t, err)
		item, ok := list.files[name]
		require.True(t, ok)
		return &node{view: view, rel: rel, item: item}
	}
	first := lookup()
	again := lookup()
	require.Equal(t, first.stableAttr(), again.stableAttr())

	replacement := file + ".tmp"
	require.NoError(t, os.WriteFile(replacement, []byte("XEX2 other"), 0600))
	require.NoError(t, os.Chtimes(replacement, stamp, stamp))
	require.NoError(t, os.Rename(replacement, file))
	second := lookup()
	require.NotEqual(t, first.stableAttr().Ino, second.stableAttr().Ino)
	require.False(t, first.item.sameConsoleFile(second.item))
}
