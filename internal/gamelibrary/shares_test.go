package gamelibrary

import (
	"encoding/binary"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/stretchr/testify/require"
)

func TestConsoleSharesFollowLibraryMatches(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "Nintendo/Famicom/Example.nes", "cartridge")
	fixture(t, root, "Disc Collection/Game.iso", "xbox")
	fixture(t, root, "PSP/Other.iso", "psp")
	fixture(t, root, "Other Xbox/Hidden.iso", "ignored")
	fixture(t, root, "Console Archive/Extracted/default.xex", "XEX2 executable")
	fixture(t, root, "Console Archive/Extracted/data/world.bin", "game data")
	fixture(t, root, "Console Archive/Extracted/.secret", "hidden")
	fixture(t, root, "Console Archive/Not a game/data/world.dat", "unmatched")
	fixture(t, root, "Console Archive/Loose.iso", "unsupported in ConnectX")
	fixture(t, root, "Only Extracted/Demo/default.xex", "XEX2 executable")
	header := make([]byte, 0xb000)
	copy(header, "LIVE")
	binary.BigEndian.PutUint32(header[0x340:], 0xad0e)
	binary.BigEndian.PutUint32(header[0x344:], 0x7000)
	binary.BigEndian.PutUint32(header[0x39d:], 1)
	binary.BigEndian.PutUint64(header[0x3a1:], 4)
	const game = "Console Archive/Native/00007000/12345678"
	fixture(t, root, game, string(header))
	fixture(t, root, game+".data/Data0000", "part")
	const separate = "Only Packages/Demo/00007000/12345678"
	fixture(t, root, separate, string(header))
	fixture(t, root, separate+".data/Data0000", "part")

	settings := Settings{Root: root, Mappings: map[string]string{
		"Disc Collection": "xbox", "Other Xbox": "ignore",
	}}
	index, err := Scan(settings)
	require.NoError(t, err)
	shares := index.ConsoleShares()
	paths := func(route string) []string {
		var paths []string
		for _, item := range shares[route] {
			paths = append(paths, item.Path)
		}
		return paths
	}
	require.Equal(t, []string{"Disc Collection/Game.iso"}, paths(""))
	require.Equal(t, []string{"games/NES/Example.nes"}, paths(netiso.MiSTerPath))
	require.ElementsMatch(t, []string{
		game, game + ".data/Data0000", separate, separate + ".data/Data0000",
		"Only Extracted/Demo/default.xex",
		"Console Archive/Extracted/default.xex", "Console Archive/Extracted/data/world.bin",
	}, paths(netiso.ConnectXPath))
}
