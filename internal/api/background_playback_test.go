package api

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/stretchr/testify/require"
)

func TestPlaybackHoldsAutomaticLibraryScanUntilLastViewer(t *testing.T) {
	tr := NewStreamTracker(nil)
	defer tr.Stop()
	s := &Server{streamTracker: tr}
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Metadata.RootPath = t.TempDir()
	root := t.TempDir()
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "music", Name: "Music", LibraryType: "music", Paths: []string{root}}}
	require.NoError(t, os.WriteFile(filepath.Join(root, "A.mp3"), []byte("sample"), 0600))
	first := nzbfilesystem.ActiveStream{PlayerID: "one", FilePath: "Movie"}
	second := nzbfilesystem.ActiveStream{PlayerID: "two", FilePath: "Show"}
	tr.SetPlayerPlaybackPresence(first, true)
	tr.SetPlayerPlaybackPresence(second, true)
	require.True(t, beginTaterLocalLibraryScan(cfg, "Checking library"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runLocalScan(ctx, cfg, taterLocalLibraryScanRequest{Incremental: true}, s.BackgroundPlayback())
		done <- err
	}()
	require.Eventually(t, func() bool { return s.getTaterLocalLibraryScanStatusWithMonitor(cfg).Phase == "waiting" }, time.Second, 10*time.Millisecond)
	tr.SetPlayerPlaybackPresence(first, false)
	require.Equal(t, "waiting", s.getTaterLocalLibraryScanStatusWithMonitor(cfg).Phase)
	require.NoFileExists(t, taterLocalLibraryIndexPath(cfg))
	tr.SetPlayerPlaybackPresence(second, false)
	require.NoError(t, <-done)
	index, err := readTaterLocalLibraryIndex(cfg)
	require.NoError(t, err)
	require.Len(t, index.Files, 1)
	require.Equal(t, "complete", getTaterLocalLibraryScanStatus(cfg).Phase)

	// Explicit scans can still run. A canceled background pass must keep
	// the last complete snapshot on disk.
	tr.SetPlayerPlaybackPresence(first, true)
	require.True(t, beginTaterLocalLibraryScan(cfg, "Manual scan"))
	_, err = runTaterLocalLibraryScan(cfg, taterLocalLibraryScanRequest{})
	require.NoError(t, err)
	saved, err := os.ReadFile(taterLocalLibraryIndexPath(cfg))
	require.NoError(t, err)
	cancel()
	require.True(t, beginTaterLocalLibraryScan(cfg, "Checking library"))
	_, err = runLocalScan(ctx, cfg, taterLocalLibraryScanRequest{}, s.BackgroundPlayback())
	require.ErrorIs(t, err, context.Canceled)
	current, err := os.ReadFile(taterLocalLibraryIndexPath(cfg))
	require.NoError(t, err)
	require.Equal(t, saved, current)
}

func TestPlaybackPromotesOnlyPendingImports(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE import_queue(id INTEGER PRIMARY KEY, priority INTEGER, updated_at DATETIME);
        INSERT INTO import_queue (id,priority) VALUES(1,2),(2,2)`)
	require.NoError(t, err)
	s := &Server{queueRepo: database.NewRepository(db, database.DialectSQLite)}
	for _, test := range []struct {
		id       int64
		status   database.QueueStatus
		expected database.QueuePriority
	}{
		{1, database.QueueStatusPending, database.QueuePriorityHigh},
		{2, database.QueueStatusPaused, database.QueuePriorityNormal},
	} {
		id, err := s.prioritizePlaybackImport(t.Context(), &database.ImportQueueItem{ID: test.id, Status: test.status, Priority: database.QueuePriorityNormal})
		require.NoError(t, err)
		require.Equal(t, test.id, id)
		var got database.QueuePriority
		require.NoError(t, db.QueryRow("SELECT priority FROM import_queue WHERE id=?", id).Scan(&got))
		require.Equal(t, test.expected, got)
	}
}
