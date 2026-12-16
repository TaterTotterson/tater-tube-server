package health

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/metadata"
	"github.com/stretchr/testify/require"
)

func TestPlaybackDefersScheduledHealthAndSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo, db := setupWorkerTestDB(t)
		db.SetMaxOpenConns(1)
		_, err := db.Exec(`CREATE TABLE system_state (key TEXT PRIMARY KEY,value TEXT NOT NULL,updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)`)
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cfg := config.DefaultConfig(t.TempDir())
		enabled := true
		cfg.Health.Enabled = &enabled
		cfg.Health.CheckIntervalSeconds = 60
		cfg.Health.LibrarySyncIntervalMinutes = 1
		cfg.Import.ImportStrategy = config.ImportStrategyNone
		cfg.Metadata.RootPath = t.TempDir()
		cfg.Health.LibraryDir = nil
		get := func() *config.Config { return cfg }
		meta := metadata.NewMetadataService(cfg.Metadata.RootPath)
		checks := NewHealthWorker(nil, repo, meta, nil, nil, get, nil)
		syncer := NewLibrarySyncWorker(meta, repo, get, nil)
		var watching atomic.Bool
		watching.Store(true)
		checks.Playback = watching.Load
		syncer.Playback = watching.Load
		go checks.run(ctx)
		syncer.StartLibrarySync(ctx)
		synctest.Wait()
		time.Sleep(61 * time.Second)
		synctest.Wait()
		require.Zero(t, checks.GetStats().TotalRunsCompleted)
		require.Nil(t, syncer.GetStatus().LastSyncResult)
		require.NoError(t, syncer.TriggerManualSync(ctx))
		synctest.Wait()
		manual := syncer.GetStatus().LastSyncResult
		require.NotNil(t, manual)
		watching.Store(false)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Zero(t, checks.GetStats().ErrorCount)
		require.EqualValues(t, 1, checks.GetStats().TotalRunsCompleted)
		resumed := syncer.GetStatus().LastSyncResult
		require.NotNil(t, resumed)
		require.True(t, resumed.CompletedAt.After(manual.CompletedAt))
	})
}
