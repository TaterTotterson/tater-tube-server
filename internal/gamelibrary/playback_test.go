package gamelibrary

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSavedGameSettingsAvailableBeforeStartupScan(t *testing.T) {
	dir := t.TempDir()
	cfg := Settings{Root: filepath.Join(t.TempDir(), "offline"), Mappings: map[string]string{"Custom": "nes"}, SaveCovers: true}
	require.NoError(t, store(filepath.Join(dir, "settings.json"), cfg))
	synctest.Test(t, func(t *testing.T) {
		var lib Library
		var watching atomic.Bool
		watching.Store(true)
		require.True(t, lib.StartBackground(t.Context(), dir, watching.Load))
		synctest.Wait()
		status := lib.Dashboard()
		require.True(t, status.Running)
		require.Equal(t, cfg, status.Settings)

		watching.Store(false)
		time.Sleep(time.Second)
		synctest.Wait()
		status = lib.Dashboard()
		require.False(t, status.Running)
		require.NotEmpty(t, status.Failure)
		require.Equal(t, cfg, status.Settings)
	})
}

func TestPlaybackKeepsGameSnapshotAvailableWhileRescanWaits(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	cfg := Settings{Root: root, Automatic: true}
	fixture(t, root, "NES/One.nes", "one")
	index, err := Scan(cfg)
	require.NoError(t, err)
	require.Len(t, index.Catalog.Games, 1)
	require.NoError(t, store(filepath.Join(dir, "settings.json"), cfg))
	lib := &Library{idx: index, dir: dir}
	fixture(t, root, "NES/Two.nes", "two")
	var watching, checked atomic.Bool
	watching.Store(true)
	require.True(t, lib.StartBackground(t.Context(), dir, func() bool { checked.Store(true); return watching.Load() }))
	require.Eventually(t, checked.Load, time.Second, 10*time.Millisecond)
	current, _ := lib.Snapshot()
	require.Same(t, index, current)
	require.True(t, lib.Dashboard().Running)
	watching.Store(false)
	require.Eventually(t, func() bool { return !lib.Dashboard().Running }, 4*time.Second, 10*time.Millisecond)
	require.Empty(t, lib.Dashboard().Failure)
	require.Equal(t, 2, lib.Dashboard().Games)
}
