package gamelibrary

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSchedulerWaitsForCompletion(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/Initial.nes", "first")
	cfg := Settings{Root: root, Automatic: true}
	require.NoError(t, store(filepath.Join(dir, "settings.json"), cfg))
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var watching atomic.Bool
		watching.Store(true)
		var lib Library
		require.True(t, lib.StartBackground(ctx, dir, watching.Load))
		go lib.RunSchedule(ctx, dir, watching.Load)
		// Hold the first scan longer than a complete check interval.
		time.Sleep(7 * time.Minute)
		synctest.Wait()
		require.True(t, lib.Dashboard().Running)
		watching.Store(false)
		time.Sleep(time.Second)
		synctest.Wait()
		d := lib.Dashboard()
		require.Empty(t, d.Failure)
		require.Equal(t, 1, d.Games)
		fixture(t, root, "NES/Second.nes", "next")
		dirName := filepath.Join(root, "NES")
		require.NoError(t, os.Chtimes(dirName, time.Now(), time.Now()))
		time.Sleep(5*time.Minute - time.Second)
		synctest.Wait()
		require.Equal(t, d.Checked, lib.Dashboard().Checked)
		require.Equal(t, 1, lib.Dashboard().Games)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		updated := lib.Dashboard()
		require.Empty(t, updated.Failure)
		require.Equal(t, 2, updated.Games)
		require.True(t, updated.Checked.Sub(d.Checked) >= 5*time.Minute)
		require.Equal(t, d.Checked, lib.fullAt)
	})
}

func TestScanDeadlines(t *testing.T) {
	cfg := Settings{Root: "/test", Automatic: true}
	lib := &Library{settings: &cfg, idx: &Index{Settings: cfg, dirs: inventory{}}}
	lib.finishedScan(false)
	end := lib.fullAt
	require.Equal(t, noScan, lib.due(end.Add(5*time.Minute-time.Nanosecond)))
	require.Equal(t, checkFolders, lib.due(end.Add(5*time.Minute)))
	// A long folder check does not consume the next cooldown or
	// postpone a full scan. Full scans take priority when both are due.
	lib.checkedAt = end.Add(12 * time.Minute)
	require.Equal(t, noScan, lib.due(end.Add(16*time.Minute)))
	require.Equal(t, checkFolders, lib.due(end.Add(17*time.Minute)))
	require.Equal(t, fullScan, lib.due(end.Add(6*time.Hour)))
	cfg.FullScanHours, cfg.ChangeCheckMinutes = 12, 15
	require.Equal(t, noScan, lib.due(end.Add(26*time.Minute)))
	require.Equal(t, checkFolders, lib.due(end.Add(27*time.Minute)))
	require.Equal(t, checkFolders, lib.due(end.Add(6*time.Hour)))
	require.Equal(t, fullScan, lib.due(end.Add(12*time.Hour)))
	cfg.Automatic = false
	require.Equal(t, noScan, lib.due(end.Add(24*time.Hour)))
	cfg.TaterPak.Disabled = true
	cfg.Automatic = true
	require.Equal(t, fullScan, lib.due(end.Add(24*time.Hour)))
}

func advanceCheck(t *testing.T, lib *Library, dir string) Dashboard {
	t.Helper()
	lib.mu.Lock()
	lib.checkedAt = time.Now().Add(-time.Hour)
	lib.mu.Unlock()
	require.True(t, lib.start(t.Context(), dir, nil, nil, true))
	return settle(t, lib)
}

func TestFolderChecksReuseUnchangedDirectories(t *testing.T) {
	dir, root, bios := t.TempDir(), t.TempDir(), t.TempDir()
	cfg := Settings{Root: root, BIOS: bios, Automatic: true}
	fixture(t, root, "NES/USA/Demo.nes", "one")
	fixture(t, root, "PSX/Demo.bin", "track")
	fixture(t, root, "PSX/Demo.cue", "FILE \"Demo.bin\" BINARY\n TRACK 01 MODE2/2352\n")
	fixture(t, root, "PSX/gamelist.xml", "<gameList><game><path>Demo.cue</path><name>Title</name></game></gameList>")
	fixture(t, bios, "boot.bin", "boot")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "SNES/Empty"), 0700))
	var lib Library
	require.True(t, lib.Start(dir, &cfg))
	first := settle(t, &lib)
	require.Equal(t, 2, first.Games)
	old, _ := lib.Snapshot()
	d := advanceCheck(t, &lib, dir)
	same, _ := lib.Snapshot()
	require.Same(t, old, same)
	require.Equal(t, first.Scanned, d.Scanned)
	require.True(t, d.Checked.After(first.Checked))
	// Force a new stamp even on coarse timestamps.
	fixture(t, root, "SNES/Empty/New/Sub.sfc", "added")
	stamp := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(root, "SNES/Empty"), stamp, stamp))
	d = advanceCheck(t, &lib, dir)
	require.Equal(t, 3, d.Games)
	next, _ := lib.Snapshot()
	require.Same(t, old.dirs["PSX"], next.dirs["PSX"])
	require.Same(t, old.dirs["NES/USA"], next.dirs["NES/USA"])
	require.NotSame(t, old.dirs["SNES/Empty"], next.dirs["SNES/Empty"])
	require.Contains(t, next.dirs, "SNES/Empty/New")
	full, err := Scan(cfg)
	require.NoError(t, err)
	require.Equal(t, full.Catalog, next.Catalog)
	require.Equal(t, full.Revision, next.Revision)
	require.Equal(t, full.Folders, next.Folders)
	require.NoError(t, os.RemoveAll(filepath.Join(root, "SNES/Empty/New")))
	d = advanceCheck(t, &lib, dir)
	require.Equal(t, 2, d.Games)
	fixture(t, root, "NES/USA/Demo.nes", "same filename replaced with longer content")
	before, _ := lib.Snapshot()
	advanceCheck(t, &lib, dir)
	still, _ := lib.Snapshot()
	require.Same(t, before, still)
	require.True(t, lib.StartManual(t.Context(), dir, &cfg))
	after := settle(t, &lib)
	require.NotEqual(t, d.PackingRevision, after.PackingRevision)
}

func TestManualScanSupersedesFolderCheck(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	cfg := Settings{Root: root, Automatic: true}
	fixture(t, root, "NES/Demo.nes", "one")
	var lib Library
	require.True(t, lib.Start(dir, &cfg))
	settle(t, &lib)
	lib.mu.Lock()
	lib.checkedAt = time.Now().Add(-time.Hour)
	lib.mu.Unlock()
	var paused atomic.Bool
	require.True(t, lib.start(t.Context(), dir, nil, func() bool { paused.Store(true); return true }, true))
	require.Eventually(t, paused.Load, time.Second, time.Millisecond)
	require.True(t, lib.Dashboard().Checking)
	require.False(t, lib.start(t.Context(), dir, nil, nil, true))
	fixture(t, root, "NES/Two.nes", "two")
	cfg.ChangeCheckMinutes = 15
	require.True(t, lib.StartManual(t.Context(), dir, &cfg))
	now := settle(t, &lib)
	require.Equal(t, 2, now.Games)
	require.Equal(t, 15, now.Settings.ChangeCheckMinutes)
	require.False(t, now.Checking)
	require.False(t, lib.start(t.Context(), dir, nil, nil, true))
}

func TestFolderCheckOfflineOrCancelledPreservesCatalog(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/Demo.nes", "one")
	var l Library
	require.True(t, l.Start(dir, &Settings{Root: root, Automatic: true}))
	settle(t, &l)
	old, _ := l.Snapshot()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := checkChanges(ctx, old, ctx.Err)
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, os.Rename(root, root+"-offline"))
	t.Cleanup(func() { _ = os.Rename(root+"-offline", root) })
	l.mu.Lock()
	l.checkedAt = time.Now().Add(-time.Hour)
	l.mu.Unlock()
	require.True(t, l.start(t.Context(), dir, nil, nil, true))
	require.Eventually(t, func() bool { return !l.Dashboard().Running }, time.Second, time.Millisecond)
	require.NotEmpty(t, l.Dashboard().Failure)
	got, _ := l.Snapshot()
	require.Same(t, old, got)
	require.False(t, l.start(t.Context(), dir, nil, nil, true))
}
