package metadata

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPlaybackDefersAndCoalescesScheduledBackups(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Metadata.RootPath = t.TempDir()
	cfg.Metadata.Backup.Path = t.TempDir()
	cfg.Health.LibraryDir = nil
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Metadata.RootPath, "a.meta"), []byte("sample"), 0600))
	worker := NewBackupWorker(func() *config.Config { return cfg })
	worker.workerCtx = t.Context()
	var watching, checked atomic.Bool
	watching.Store(true)
	worker.Playback = func() bool { checked.Store(true); return watching.Load() }
	done := make(chan struct{})
	go func() { defer close(done); worker.performBackup() }()
	require.Eventually(t, checked.Load, time.Second, 10*time.Millisecond)
	worker.performBackup()
	files, err := os.ReadDir(cfg.Metadata.Backup.Path)
	require.NoError(t, err)
	require.Empty(t, files)
	watching.Store(false)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("backup never resumed")
	}
	files, err = os.ReadDir(cfg.Metadata.Backup.Path)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.FileExists(t, filepath.Join(cfg.Metadata.Backup.Path, files[0].Name(), "a.meta"))
}
