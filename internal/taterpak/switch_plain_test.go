package taterpak

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A user-owned fixture validates the worker's Switch reconstruction.
func TestSwitchPlainReconstruction(t *testing.T) {
	sample, keys := os.Getenv("TATERPAK_TEST_SWITCH_SAMPLE"), os.Getenv("TATERPAK_TEST_SWITCH_KEYS")
	if sample == "" || keys == "" || !Available() {
		t.Skip("set TATERPAK_TEST_SWITCH_SAMPLE and TATERPAK_TEST_SWITCH_KEYS with the worker installed")
	}
	if !strings.EqualFold(filepath.Ext(sample), ".nsp") {
		t.Skip("this test needs an NSP fixture")
	}
	t.Setenv("TATERPAK_SWITCH_KEYS", keys)
	archiveInput := os.Getenv("TATERPAK_TEST_SWITCH_ARCHIVE")
	source, err := os.Open(sample)
	require.NoError(t, err)
	defer source.Close()
	name := filepath.Base(sample)
	archiveDir, archiveName := filepath.Dir(archiveInput), filepath.Base(archiveInput)
	if archiveInput == "" {
		staged, output := t.TempDir(), t.TempDir()
		copy, err := os.OpenFile(filepath.Join(staged, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		require.NoError(t, err)
		_, err = io.Copy(copy, source)
		require.NoError(t, err)
		require.NoError(t, copy.Close())
		root, err := os.OpenRoot(output)
		require.NoError(t, err)
		defer root.Close()
		_, _, err = PackWithMetadata(context.Background(), staged, []string{name}, root, Options{}, Metadata{System: "switch"})
		require.NoError(t, err)
		archiveDir, archiveName = output, strings.TrimSuffix(name, ".nsp")+".tpak"
	}
	archive, err := Inspect(context.Background(), archiveDir, archiveName)
	require.NoError(t, err)
	require.True(t, archive.Members[0].Mapped)
	require.Equal(t, "switch", archive.Members[0].Reconstruction)
	require.Equal(t, name, archive.Members[0].Name)
	if archiveInput == "" {
		require.EqualValues(t, 32<<20, archive.BlockSize)
		require.NoError(t, archive.Verify(context.Background()))
	}
	var cache Store
	cache.Configure(Options{MemoryMiB: 128, DiskGiB: 2})
	defer cache.Close()
	opened := time.Now()
	game, err := cache.Open(context.Background(), archive, name, false)
	require.NoError(t, err)
	t.Logf("range reader ready in %s", time.Since(opened))
	defer game.Close()
	if archive.Bytes > 32<<20 {
		require.Zero(t, cache.Stats().Disk, "Switch ranges should not stage the entire NSP")
	}
	start := make([]byte, 16)
	first := time.Now()
	_, err = game.ReadAt(start, 0)
	require.NoError(t, err)
	t.Logf("first 16 bytes in %s", time.Since(first))
	expected := make([]byte, len(start))
	_, err = source.ReadAt(expected, 0)
	require.NoError(t, err)
	require.Equal(t, expected, start)
	for _, offset := range []int64{min(archive.BlockSize-80, archive.Bytes-150),
		min(archive.Bytes/2, archive.Bytes-150), archive.Bytes - 150} {
		actual := make([]byte, 150)
		_, err = game.ReadAt(actual, offset)
		require.NoError(t, err)
		want := make([]byte, len(actual))
		_, err = source.ReadAt(want, offset)
		require.NoError(t, err)
		require.Equal(t, want, actual)
	}
	hash := sha256.New()
	streamed := time.Now()
	_, err = io.Copy(hash, game)
	require.NoError(t, err)
	t.Logf("full range stream in %s", time.Since(streamed))
	require.Equal(t, archive.Members[0].SHA256, fmt.Sprintf("%x", hash.Sum(nil)))
	download, err := cache.OpenStream(t.Context(), archive, name)
	require.NoError(t, err)
	hash.Reset()
	n, err := io.Copy(hash, download)
	require.NoError(t, err)
	require.NoError(t, download.Close())
	require.Equal(t, archive.Bytes, n)
	require.Equal(t, archive.Members[0].SHA256, fmt.Sprintf("%x", hash.Sum(nil)))
	f, err := archive.open()
	require.NoError(t, err)
	require.ErrorContains(t, run(context.Background(), f, nil, "plan"), "Needs reconstruction")
	require.NoError(t, f.Close())
}
