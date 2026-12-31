package gamelibrary

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSwitchInstallBundleMatchesFoldersAndLatestVersions(t *testing.T) {
	game := func(id, folder, name string, size int64) Game {
		return Game{System: "switch", Folder: folder,
			Files: []File{{ID: id, Name: name, Size: size, Version: "hash-" + id}}}
	}
	idx := &Index{Catalog: Catalog{Games: []Game{
		game("base", "nsp/base", "Example [0100D870045B6000][v0].nsp", 100),
		game("old", "nsp/updates", "Example [0100D870045B6800][v65536].nsp", 20),
		game("new", "nsp/updates", "Example [0100D870045B6800][v131072].nsp", 30),
		game("dlc-a", "nsp/dlc", "Example [Bonus A] [0100D870045B7001][v0].nsp", 10),
		game("dlc-b", "nsp/dlc", "Example [Bonus B] [0100D870045B7002][v0].nsp", 11),
		game("other", "nsp/dlc", "Other [0100D870045B9001][v0].nsp", 12),
		game("wrong", "nsp/base", "Wrong [0100D870045B6800][v999999].nsp", 1),
	}}}
	require.True(t, SwitchBaseGame(idx.Catalog.Games[0]))
	require.False(t, SwitchBaseGame(idx.Catalog.Games[1]))
	baseID, found := SwitchBaseApplicationID(idx.Catalog.Games[0])
	require.True(t, found)
	require.Equal(t, uint64(0x0100D870045B6000), baseID)
	_, found = SwitchBaseApplicationID(idx.Catalog.Games[1])
	require.False(t, found)
	bundle, ok := idx.SwitchInstallBundle("base")
	require.True(t, ok)
	require.Equal(t, uint64(0x0100D870045B6000), bundle.ApplicationID)
	require.Len(t, bundle.Packages, 4)
	require.Equal(t, []string{"base", "new", "dlc-a", "dlc-b"}, []string{
		bundle.Packages[0].File.ID, bundle.Packages[1].File.ID,
		bundle.Packages[2].File.ID, bundle.Packages[3].File.ID})
	_, ok = idx.SwitchInstallBundle("old")
	require.False(t, ok)

	// The same packages can sit directly under Switch/base, updates and dlc.
	for i := range idx.Catalog.Games {
		idx.Catalog.Games[i].Folder = strings.TrimPrefix(idx.Catalog.Games[i].Folder, "nsp/")
	}
	bundle, ok = idx.SwitchInstallBundle("base")
	require.True(t, ok)
	require.Len(t, bundle.Packages, 4)
}

func TestSwitchFilenameRejectsAmbiguousPackages(t *testing.T) {
	for _, name := range []string{
		"Example.nsp", "Example [0100D870045B6000].nsp",
		"Example [0100D870045B6000][v-1].nsp",
		"Example [0100D870045B6000][v0].xci",
		"Example [0100D870045B6000][v4294967296].nsp",
	} {
		_, _, ok := switchFilename(name)
		require.False(t, ok, name)
	}
}
