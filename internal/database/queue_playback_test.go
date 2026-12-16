package database

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaybackClaimLeavesBackgroundAndPausedItemsAlone(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	setupQueueSchema(t, db)
	_, err = db.Exec(`INSERT INTO import_queue (id,nzb_path,status,priority) VALUES
        (1,'regular.nzb','pending',2),(2,'later.nzb','pending',3),
        (3,'manual.nzb','paused',1),(4,'play.nzb','pending',1)`)
	require.NoError(t, err)
	repo := NewQueueRepository(db, DialectSQLite)
	play, err := repo.ClaimHighPriorityItem(t.Context())
	require.NoError(t, err)
	require.NotNil(t, play)
	require.EqualValues(t, 4, play.ID)
	none, err := repo.ClaimHighPriorityItem(t.Context())
	require.NoError(t, err)
	require.Nil(t, none)
	require.Equal(t, "paused", getQueueItemStatus(t, db, 3))
	for _, id := range []int64{1, 2} {
		item, err := repo.GetQueueItem(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, QueueStatusPending, item.Status)
		require.Nil(t, item.StartedAt)
		require.Zero(t, item.RetryCount)
		next, err := repo.ClaimNextQueueItem(t.Context())
		require.NoError(t, err)
		require.NotNil(t, next)
		require.Equal(t, id, next.ID)
	}
}
