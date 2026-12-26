package taterpak

import (
	"bytes"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamPairedDiscWithSectorMap(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	const sectorSize, sectors = 2352, 3072
	bin := make([]byte, sectorSize*sectors)
	// Repeated Mode 2 sectors use different addresses. Keep enough distinct
	// literals to put the map footer beyond the first compressed block.
	random := rand.New(rand.NewPCG(1, 2))
	literals := make([]byte, (sectorSize-16)*256)
	for i := range literals {
		literals[i] = byte(random.Uint32())
	}
	bcd := func(n int) byte { return byte(n/10*16 + n%10) }
	for i := range sectors {
		sector := bin[i*sectorSize : (i+1)*sectorSize]
		copy(sector[1:11], bytes.Repeat([]byte{0xff}, 10))
		frames := i + 150
		sector[12], sector[13], sector[14], sector[15] = bcd(frames/4500), bcd(frames/75%60), bcd(frames%75), 2
		literal := (i % 256) * (sectorSize - 16)
		copy(sector[16:], literals[literal:])
	}
	pvd := bin[16*sectorSize:]
	copy(pvd[24:], "\x01CD001\x01")
	copy(pvd[32:], "PLAYSTATION                     ")
	cue := []byte("FILE \"Disc.bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	src, root := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "Disc.bin"), bin, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(src, "Disc.cue"), cue, 0600))
	require.NoError(t, run(t.Context(), nil, nil, "pack", "fast", src, root))
	a, err := Inspect(t.Context(), root, "Disc.tpak")
	require.NoError(t, err)
	member, ok := a.Member("Disc.bin")
	require.True(t, ok)
	require.Equal(t, "sectors", member.Reconstruction)
	var cache Store
	defer cache.Close()
	for _, item := range []struct {
		name string
		data []byte
	}{{"Disc.cue", cue}, {"Disc.bin", bin}} {
		r, err := cache.OpenStream(t.Context(), a, item.name)
		require.NoError(t, err)
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		require.Equal(t, len(item.data), len(data))
		require.Equal(t, sha256.Sum256(item.data), sha256.Sum256(data))
	}
	require.Equal(t, 1, cache.Stats().Entries, "both members share one validated plan")
	require.Zero(t, cache.Stats().Disk)
}

func TestStreamGameCubePadding(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	data := make([]byte, 2<<20)
	copy(data, "TST001")
	copy(data[28:], "\xc2\x33\x9f\x3d")
	src, root := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "Cube.iso"), data, 0600))
	require.NoError(t, run(t.Context(), nil, nil, "pack", "fast", src, root))
	a, err := Inspect(t.Context(), root, "Cube.tpak")
	require.NoError(t, err)
	require.Equal(t, "gamecube", a.Members[0].Reconstruction)
	var cache Store
	defer cache.Close()
	r, err := cache.OpenStream(t.Context(), a, "Cube.iso")
	require.NoError(t, err)
	defer r.Close()
	got, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, sha256.Sum256(data), sha256.Sum256(got))
	require.Zero(t, cache.Stats().Disk)
}

func TestStreamKeepsFinalByteUntilVerified(t *testing.T) {
	var received bytes.Buffer
	out := verifiedOutput{dest: &received, remaining: 6, sum: sha256.New()}
	_, err := out.Write([]byte("ABC"))
	require.NoError(t, err)
	require.Equal(t, "ABC", received.String(), "download starts before the member is complete")
	_, err = out.Write([]byte("DEF"))
	require.NoError(t, err)
	require.Equal(t, "ABCDE", received.String())
	require.Error(t, out.finish(Member{Size: 6, SHA256: "wrong"}))
	require.Equal(t, "ABCDE", received.String(), "a corrupt member must never complete")
}
