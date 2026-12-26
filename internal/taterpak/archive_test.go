package taterpak

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, size int) (*Archive, []byte) {
	t.Helper()
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	root := t.TempDir()
	src := t.TempDir()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i / 65536 % 37)
	}
	require.NoError(t, os.WriteFile(filepath.Join(src, "Game.iso"), data, 0600))
	require.NoError(t, run(t.Context(), nil, nil, "pack", "fast", src, root))
	a, err := Inspect(t.Context(), root, "Game.tpak")
	require.NoError(t, err)
	return a, data
}

func TestPlayback(t *testing.T) {
	a, data := fixture(t, 150000)
	var s Store
	defer s.Close()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			r, err := s.Open(t.Context(), a, "Game.iso", false)
			if err != nil {
				t.Error(err)
				return
			}
			defer r.Close()
			got, err := io.ReadAll(r)
			if err != nil || string(got) != string(data) {
				t.Error("incorrect restored bytes")
			}
		})
	}
	wg.Wait()
	require.Equal(t, 1, s.Stats().Entries)
	require.NoError(t, os.Rename(filepath.Join(a.Root, a.Rel), filepath.Join(a.Root, "gone")))
	_, err := s.Open(t.Context(), a, "Game.iso", false)
	require.Error(t, err)
}

func TestDeferredMemberPinsArchiveWithoutPreparingIt(t *testing.T) {
	a, data := fixture(t, 150000)
	var store Store
	defer store.Close()
	metadataOnly, err := store.OpenDeferred(a, "Game.iso")
	require.NoError(t, err)
	require.NoError(t, metadataOnly.Close())
	require.Zero(t, store.Stats().Entries)

	reader, err := store.OpenDeferred(a, "Game.iso")
	require.NoError(t, err)
	defer reader.Close()
	require.NoError(t, os.Rename(filepath.Join(a.Root, a.Rel), filepath.Join(a.Root, "moved.tpak")))
	require.Zero(t, store.Stats().Entries)
	got := make([]byte, 128)
	n, err := reader.ReadAt(t.Context(), got, 64)
	require.NoError(t, err)
	require.Equal(t, len(got), n)
	require.Equal(t, data[64:64+len(got)], got)
	require.Equal(t, 1, store.Stats().Entries)
	_, err = store.OpenDeferred(a, "Game.iso")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestArchiveRevision(t *testing.T) {
	a, _ := fixture(t, 1000)
	archive, err := os.ReadFile(filepath.Join(a.Root, a.Rel))
	require.NoError(t, err)
	require.Equal(t, []byte("TPKX\x05"), archive[:5])
	indexEnd := 12 + int(binary.LittleEndian.Uint32(archive[8:12]))
	for _, revision := range []byte{3, 4} {
		old := bytes.Clone(archive)
		old[4] = revision
		digest := sha256.Sum256(old[:indexEnd])
		copy(old[indexEnd:], digest[:])
		require.NoError(t, os.WriteFile(filepath.Join(a.Root, "Old.tpak"), old, 0600))
		_, err = Inspect(t.Context(), a.Root, "Old.tpak")
		require.ErrorContains(t, err, "Unsupported TPKX revision")
	}
}

func TestRandomAndDisk(t *testing.T) {
	a, data := fixture(t, 33<<20+101)
	dir := t.TempDir()
	var s Store
	s.Configure(Options{MemoryMiB: 32, Directory: dir, DiskGiB: 1})
	defer s.Close()
	h, err := s.Open(t.Context(), a, "Game.iso", true)
	require.NoError(t, err)
	for _, off := range []int{len(data) - 256, 0, blockSize*4 - 50, blockSize * 34, 99} {
		buf := make([]byte, 256)
		n, err := h.ReadAt(buf, int64(off))
		require.NoError(t, err)
		require.Equal(t, len(buf), n)
		require.Equal(t, data[off:off+n], buf)
	}
	require.Zero(t, s.Stats().Disk)
	require.Less(t, s.Stats().Memory, int64(10<<20))
	h.Close()
	h, err = s.Open(t.Context(), a, "Game.iso", false)
	require.NoError(t, err)
	require.Equal(t, a.Bytes, s.Stats().Disk)
	s.Close()
	buf := make([]byte, 128)
	_, err = h.ReadAt(buf, 901000)
	require.NoError(t, err)
	require.Equal(t, data[901000:901128], buf)
	h.Close()
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestSwitchVerifiedRangeDownloads(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker for native tests")
	}
	// Use Switch metadata on a synthetic member to exercise Switch-style verification.
	t.Setenv("TATERPAK_SWITCH_KEYS", "")
	src, root := t.TempDir(), t.TempDir()
	data := make([]byte, 33<<20+120)
	rand.Read(data[:blockSize])
	// Include repeated references and a partial final block.
	copy(data[4*blockSize:], data[:blockSize])
	copy(data[len(data)-12:], "example tail")
	require.NoError(t, os.WriteFile(filepath.Join(src, "Game.iso"), data, 0600))
	require.NoError(t, run(t.Context(), nil, nil, "pack", "fast", src, root, "switch", "", "", "", "", "", "", "", ""))
	a, err := Inspect(t.Context(), root, "Game.tpak")
	require.NoError(t, err)
	require.EqualValues(t, blockSize, a.BlockSize)
	require.Equal(t, "switch", a.Metadata.System)
	var s Store
	s.Configure(Options{MemoryMiB: 32})
	defer s.Close()
	digest := a.Members[0].SHA256
	a.Members[0].SHA256 = strings.Repeat("0", 64)
	_, err = s.Open(t.Context(), a, "Game.iso", false)
	require.Error(t, err)
	require.Zero(t, s.Stats().Entries)
	a.Members[0].SHA256 = digest
	for _, off := range []int{len(data) - 150, 0, blockSize - 80, 4*blockSize - 25} {
		handle, err := s.Open(t.Context(), a, "Game.iso", false)
		require.NoError(t, err)
		buf := make([]byte, 150)
		n, err := handle.ReadAt(buf, int64(off))
		require.NoError(t, err)
		require.Equal(t, len(buf), n)
		require.True(t, bytes.Equal(data[off:off+n], buf))
		require.NoError(t, handle.Close())
	}
	require.Zero(t, s.Stats().Disk)
	require.Less(t, s.Stats().Memory, int64(10<<20))
}

func TestSwitchLargeBlockPlayback(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	const largeBlock = 32 << 20
	src, root := t.TempDir(), t.TempDir()
	data := make([]byte, 2*largeBlock+151)
	for i := range data {
		data[i] = byte(i/65536 + i%31)
	}
	require.NoError(t, os.WriteFile(filepath.Join(src, "Game.iso"), data, 0600))
	out, err := os.OpenRoot(root)
	require.NoError(t, err)
	defer out.Close()
	_, _, err = PackWithProgress(t.Context(), src, []string{"Game.iso"}, out, Options{Mode: "64"},
		Metadata{System: "switch"}, nil)
	require.NoError(t, err)
	a, err := Inspect(t.Context(), root, "Game.tpak")
	require.NoError(t, err)
	require.EqualValues(t, largeBlock, a.BlockSize)
	require.NoError(t, a.Verify(t.Context()))

	var streaming Store
	streaming.Configure(Options{MemoryMiB: 32})
	defer streaming.Close()
	download, err := streaming.OpenStream(t.Context(), a, "Game.iso")
	require.NoError(t, err)
	digest := sha256.New()
	n, err := io.Copy(digest, download)
	require.NoError(t, err)
	require.NoError(t, download.Close())
	require.Equal(t, int64(len(data)), n)
	require.Equal(t, a.Members[0].SHA256, fmt.Sprintf("%x", digest.Sum(nil)))
	require.Zero(t, streaming.Stats().Disk)

	for _, memory := range []int{128, 32} {
		t.Run(fmt.Sprintf("%dMiB", memory), func(t *testing.T) {
			var store Store
			store.Configure(Options{MemoryMiB: memory, Directory: t.TempDir()})
			defer store.Close()
			h, err := store.Open(t.Context(), a, "Game.iso", false)
			require.NoError(t, err)
			defer h.Close()
			for _, off := range []int{0, largeBlock - 37, 2*largeBlock - 33, len(data) - 110} {
				got := make([]byte, 120)
				n, err := h.ReadAt(got, int64(off))
				if off+len(got) > len(data) {
					require.ErrorIs(t, err, io.EOF)
					require.Equal(t, len(data)-off, n)
				} else {
					require.NoError(t, err)
					require.Equal(t, len(got), n)
				}
				require.Equal(t, data[off:off+n], got[:n])
			}
			if memory > 32 {
				require.Zero(t, store.Stats().Disk)
			} else {
				require.Equal(t, a.Bytes, store.Stats().Disk)
			}
		})
	}
}

func TestSwitchSkipBeforePublishing(t *testing.T) {
	t.Setenv("TATERPAK_SWITCH_KEYS", "")
	for _, name := range []string{"Game.NSP", "Game.xci", "Game.nsz", "Game.xcz"} {
		t.Run(name, func(t *testing.T) {
			src, root := t.TempDir(), t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(src, name), []byte("package fixture"), 0600))
			out, err := os.OpenRoot(root)
			require.NoError(t, err)
			defer out.Close()
			_, _, err = PackWithMetadata(t.Context(), src, []string{name}, out, Options{}, Metadata{})
			require.ErrorIs(t, err, ErrSwitchKeys)
			files, err := os.ReadDir(root)
			require.NoError(t, err)
			require.Empty(t, files)
			if Available() {
				err = run(t.Context(), nil, nil, "pack", "fast", src, filepath.Join(root, "output"))
				require.ErrorContains(t, err, "TATERPAK_SWITCH_KEYS")
				require.NoDirExists(t, filepath.Join(root, "output"))
			}
		})
	}
}

func TestCorrupt(t *testing.T) {
	a, _ := fixture(t, 900000)
	filename := filepath.Join(a.Root, a.Rel)
	contents, err := os.ReadFile(filename)
	require.NoError(t, err)
	contents[len(contents)-1] ^= 1
	require.NoError(t, os.WriteFile(filename, contents, 0600))
	a, err = Inspect(t.Context(), a.Root, a.Rel)
	require.NoError(t, err)
	var s Store
	defer s.Close()
	_, err = s.Open(t.Context(), a, "Game.iso", false)
	require.Error(t, err)
	f, err := a.open()
	require.NoError(t, err)
	defer f.Close()
	_, err = s.random(t.Context(), a, f)
	require.Error(t, err)
	require.Zero(t, s.Stats().Entries)
}

func TestCorruptAfterRangeOpen(t *testing.T) {
	a, _ := fixture(t, 33<<20+101)
	var s Store
	s.Configure(Options{MemoryMiB: 32})
	defer s.Close()
	h, err := s.Open(t.Context(), a, "Game.iso", true)
	require.NoError(t, err)
	defer h.Close()

	f, err := os.OpenFile(filepath.Join(a.Root, a.Rel), os.O_RDWR, 0)
	require.NoError(t, err)
	defer f.Close()
	payloadEnd := a.Source.Size() - sha256.Size - 1
	changed := []byte{0}
	_, err = f.ReadAt(changed, payloadEnd)
	require.NoError(t, err)
	changed[0] ^= 1
	_, err = f.WriteAt(changed, payloadEnd)
	require.NoError(t, err)

	buf := make([]byte, 32)
	n, err := h.ReadAt(buf, a.Bytes-int64(len(buf)))
	require.ErrorContains(t, err, "Compressed block changed after range open")
	require.Zero(t, n)
}

func TestReservations(t *testing.T) {
	var s Store
	s.Configure(Options{MemoryMiB: 32})
	defer s.Close()
	fill := func(*entry) error { return nil }
	_, unpin, err := s.acquire(context.Background(), "one", 0, 30<<20, fill)
	require.NoError(t, err)
	_, _, err = s.acquire(t.Context(), "two", 0, 10<<20, fill)
	require.Error(t, err)
	unpin()
	_, release, err := s.acquire(t.Context(), "two", 0, 10<<20, fill)
	require.NoError(t, err)
	release()
	require.Equal(t, int64(10<<20), s.Stats().Memory)
}
