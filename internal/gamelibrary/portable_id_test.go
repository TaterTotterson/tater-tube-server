package gamelibrary

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPackMetadataNativeIDs(t *testing.T) {
	xbox := packMetadata(Game{System: "xbox", XboxTitleID: 0x4D530021})
	require.Equal(t, "title_id", xbox.NativeIDType)
	require.Equal(t, "4D530021", xbox.NativeID)

	switchGame := packMetadata(Game{System: "switch", Files: []File{{Name: "Game [0100000000010000][v0].nsp"}}})
	require.Equal(t, "title_id", switchGame.NativeIDType)
	require.Equal(t, "0100000000010000", switchGame.NativeID)

	unknown := packMetadata(Game{System: "nes", Files: []File{{Name: "Game.nes"}}})
	require.Empty(t, unknown.NativeID)
}
