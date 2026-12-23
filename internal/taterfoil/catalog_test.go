package taterfoil

import (
	"crypto/aes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestPhooeyFoilFormats(t *testing.T) {
	for _, test := range []struct{ system, ext, want string }{
		{"switch", "NSP", "Switch"}, {"switch", "nsz", "Switch"}, {"switch", "xci", "Switch"}, {"switch", "xcz", "Switch"},
		{"n64", "z64", "N64"}, {"dreamcast", "chd", "Dreamcast"}, {"psp", "cso", "PSP"},
		{"gb", "gb", "Gameboy"}, {"gba", "gba", "GameboyAdvanced"}, {"gbc", "gbc", "GameboyColor"},
		{"nes", "nes", "Nintendo"}, {"sega32x", "32x", "Sega32X"}, {"gamegear", "gg", "Gamegear"},
		{"sms", "sms", "SegaMasterSystem"}, {"genesis", "md", "Megadrive"}, {"snes", "sfc", "Supernintendo"},
		{"xbox", "cso", ""}, {"psx", "chd", ""}, {"switch", "zip", ""}, {"nes", "tpak", ""},
	} {
		g := gamelibrary.Game{System: test.system, Files: []gamelibrary.File{{Name: "Game." + test.ext, Size: 1}}}
		require.Equal(t, test.want, format(g), test.system)
		g.Files = append(g.Files, g.Files[0])
		require.Empty(t, format(g))
	}
}

// Verify the shop container using a fresh test recipient. No client secrets
// or console packages are needed for this compatibility test.
func TestCatalogWireFormat(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	raw := []byte(`{"total":0,"files":[],"themes":[],"success":"Tater Foil"}`)
	data, err := encode(raw, &key.PublicKey)
	require.NoError(t, err)
	require.Equal(t, "TINFOIL\xfd", string(data[:8]))
	session, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, data[8:264], nil)
	require.NoError(t, err)
	cipher, err := aes.NewCipher(session)
	require.NoError(t, err)
	length := binary.LittleEndian.Uint64(data[264:272])
	payload := data[272:]
	require.Equal(t, 0, len(payload)%aes.BlockSize)
	require.Greater(t, uint64(len(payload)), length)
	for i := 0; i < len(payload); i += aes.BlockSize {
		cipher.Decrypt(payload[i:], payload[i:])
	}
	require.Equal(t, make([]byte, len(payload)-int(length)), payload[length:])
	reader, err := zstd.NewReader(nil)
	require.NoError(t, err)
	defer reader.Close()
	unpacked, err := reader.DecodeAll(payload[:length], nil)
	require.NoError(t, err)
	require.Equal(t, raw, unpacked)
}
