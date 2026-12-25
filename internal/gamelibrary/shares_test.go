package gamelibrary

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMiSTerFilesFollowLibraryMatches(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "Nintendo/Famicom/Example.nes", "cartridge")
	fixture(t, root, "Disc Collection/Game.iso", "xbox")
	fixture(t, root, "PSP/Other.iso", "psp")
	fixture(t, root, "Other Xbox/Hidden.iso", "ignored")
	idx, err := Scan(Settings{Root: root, Mappings: map[string]string{
		"Disc Collection": "xbox", "Other Xbox": "ignore",
	}})
	require.NoError(t, err)
	files := idx.MiSTerFiles()
	require.Len(t, files, 1)
	require.Equal(t, "games/NES/Example.nes", files[0].Path)
	for _, game := range idx.Catalog.Games {
		if game.System == "xbox" {
			file, ok := idx.XboxDisc(game.ID)
			require.True(t, ok)
			require.Equal(t, "Game.iso", file.Name)
			return
		}
	}
	t.Fatal("Xbox discs must still appear in Game Library")
}
