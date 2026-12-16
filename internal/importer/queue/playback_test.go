package queue

import (
	"context"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/stretchr/testify/require"
)

type playbackClaims struct{ high, all int }

func (r *playbackClaims) ClaimHighPriorityItem(context.Context) (*database.ImportQueueItem, error) {
	r.high++
	return nil, nil
}
func (r *playbackClaims) ClaimNextQueueItem(context.Context) (*database.ImportQueueItem, error) {
	r.all++
	return nil, nil
}

func TestPlaybackChangesAdmissionWithoutTogglingManualPause(t *testing.T) {
	m := newTestManager(1)
	claims := &playbackClaims{}
	m.claimer = NewClaimer(claims)
	watching := true
	m.SetPlaybackSignal(func() bool { return watching })
	m.processNextItem(t.Context(), 1)
	require.Equal(t, playbackClaims{high: 1}, *claims)
	require.False(t, m.IsPaused())
	m.Pause()
	watching = false
	require.True(t, m.IsPaused())
	m.Resume()
	m.processNextItem(t.Context(), 1)
	require.Equal(t, playbackClaims{high: 1, all: 1}, *claims)
}
