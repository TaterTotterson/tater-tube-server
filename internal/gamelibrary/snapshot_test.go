package gamelibrary

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

// Hold the refresh at its first checkpoint so that the only possible source
// for the visible library is the previous completed scan.
func pausedRefresh(t *testing.T, l *Library, dir string) {
	t.Helper()
	var checked atomic.Bool
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		require.Eventually(t, func() bool { return !l.Dashboard().Running }, time.Second, time.Millisecond)
	})
	require.True(t, l.StartBackground(ctx, dir, func() bool { checked.Store(true); return true }))
	require.Eventually(t, checked.Load, 2*time.Second, time.Millisecond)
	require.True(t, l.Dashboard().Running)
	require.False(t, l.Dashboard().Saving)
}

func TestRestartCatalogUsableBeforeScanAndSaveTakesPriority(t *testing.T) {
	root, bios, dir := t.TempDir(), t.TempDir(), t.TempDir()
	fixture(t, root, "NES/USA/One.nes", "first game")
	fixture(t, bios, "firmware.bin", "firmware")
	cfg := Settings{Root: root, BIOS: bios, OnlineCovers: true, Automatic: true}
	var first Library
	require.True(t, first.Start(dir, &cfg))
	d := settle(t, &first)
	require.FileExists(t, filepath.Join(dir, snapshotName))
	old, _ := first.Snapshot()
	require.NotEmpty(t, old.covers)
	fixture(t, root, "NES/Two.nes", "second game")
	var restarted Library
	pausedRefresh(t, &restarted, dir)
	cached, _ := restarted.Snapshot()
	require.NotNil(t, cached)
	require.Equal(t, old.Catalog, cached.Catalog)
	require.Equal(t, old.covers, cached.covers)
	require.Equal(t, old.files, cached.files)
	require.Equal(t, d.Storage, restarted.Dashboard().Storage)
	require.Equal(t, d.LibraryFiles, restarted.Dashboard().LibraryFiles)
	require.Equal(t, d.LibraryBytes, restarted.Dashboard().LibraryBytes)
	require.Equal(t, d.Scanned, restarted.Dashboard().Scanned)
	require.Equal(t, d.PackingRevision, restarted.Dashboard().PackingRevision)
	require.False(t, restarted.StartBackground(t.Context(), dir, nil))
	cfg.Automatic = false
	require.True(t, restarted.StartManual(t.Context(), dir, &cfg))
	done := settle(t, &restarted)
	require.Equal(t, 2, done.Games)
	require.False(t, done.Settings.Automatic)
	require.False(t, done.Saving)
	require.NotNil(t, loadCatalog(dir, cfg))
	require.Nil(t, loadCatalog(dir, old.Settings))
}

func TestSnapshotHandlesOfflineAndDamagedCache(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	cfg := Settings{Root: root}
	fixture(t, root, "NES/Game.nes", "original")
	var first Library
	require.True(t, first.Start(dir, &cfg))
	d := settle(t, &first)
	offline := root + "-offline"
	require.NoError(t, os.Rename(root, offline))
	t.Cleanup(func() { _ = os.Rename(offline, root) })
	var restarted Library
	require.True(t, restarted.StartBackground(t.Context(), dir, nil))
	require.Eventually(t, func() bool { return !restarted.Dashboard().Running }, time.Second, time.Millisecond)
	require.NotEmpty(t, restarted.Dashboard().Failure)
	require.Equal(t, d.Scanned, restarted.Dashboard().Scanned)
	require.Equal(t, d.Games, restarted.Dashboard().Games)
	require.Equal(t, d.LibraryFiles, restarted.Dashboard().LibraryFiles)
	require.Equal(t, d.LibraryBytes, restarted.Dashboard().LibraryBytes)
	idx, _ := restarted.Snapshot()
	require.NotNil(t, idx)
	_, _, err := idx.Open(idx.Catalog.Games[0].Files[0].ID)
	require.Error(t, err)
	require.NoError(t, os.Rename(offline, root))
	file := filepath.Join(dir, snapshotName)
	b, err := os.ReadFile(file)
	require.NoError(t, err)
	b[len(b)-1] ^= 1
	require.NoError(t, os.WriteFile(file, b, 0600))
	require.Nil(t, loadCatalog(dir, cfg))
	var rebuild Library
	require.True(t, rebuild.StartBackground(t.Context(), dir, nil))
	require.Equal(t, 1, settle(t, &rebuild).Games)
	require.NotNil(t, loadCatalog(dir, cfg))
	require.True(t, rebuild.Start(dir, &Settings{}))
	require.Zero(t, settle(t, &rebuild).Games)
	require.NoFileExists(t, file)
}

func TestPackingTakesPriorityAndCachedArchiveIsVerified(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	root, dir := t.TempDir(), t.TempDir()
	cfg := Settings{Root: root, Automatic: true, TaterPak: taterpak.Options{Mode: "fast"}}
	content := strings.Repeat("Test data", 3000)
	fixture(t, root, "NES/One.nes", content)
	var first Library
	require.True(t, first.Start(dir, &cfg))
	d := settle(t, &first)
	var restarted Library
	defer restarted.Paks.Close()
	pausedRefresh(t, &restarted, dir)
	req := ManagementRequest{Action: "manage", System: "nes", Revision: "stale"}
	require.Error(t, restarted.Manage(t.Context(), dir, req))
	require.True(t, restarted.Dashboard().Running)
	req.Revision = d.PackingRevision
	require.NoError(t, restarted.Manage(t.Context(), dir, req))
	packed := settle(t, &restarted)
	require.Equal(t, 1, packed.Packing.Packed)
	var next Library
	defer next.Paks.Close()
	pausedRefresh(t, &next, dir)
	require.Equal(t, packed.Storage, next.Dashboard().Storage)
	idx, _ := next.Snapshot()
	require.NotNil(t, idx)
	id := idx.Catalog.Games[0].Files[0].ID
	require.True(t, idx.IsPacked(id))
	r, _, err := idx.Download(t.Context(), id, &next.Paks)
	require.NoError(t, err)
	got, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	require.Equal(t, content, string(got))
	fixture(t, root, "NES/One.tpak", "damaged archive")
	_, _, err = idx.Download(t.Context(), id, &next.Paks)
	require.Error(t, err)
}

type transientDirectory struct {
	fs.FS
	attempts int
	err      error
}

func (d *transientDirectory) ReadDir(name string) ([]fs.DirEntry, error) {
	d.attempts++
	if d.attempts == 1 {
		return nil, &fs.PathError{Op: "fdopendir", Path: name, Err: d.err}
	}
	return fs.ReadDir(d.FS, name)
}

func TestScanRetriesTransientDirectoryError(t *testing.T) {
	dir := t.TempDir()
	fixture(t, dir, "sub/game.nes", "bytes")
	d := &transientDirectory{FS: os.DirFS(dir), err: syscall.ENOTDIR}
	files, err := (scanFS{d, t.Context()}).ReadDir("sub")
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, 2, d.attempts)
	d.attempts, d.err = 0, fs.ErrPermission
	_, err = (scanFS{d, t.Context()}).ReadDir("sub")
	require.ErrorIs(t, err, fs.ErrPermission)
	require.Equal(t, 1, d.attempts)
}
