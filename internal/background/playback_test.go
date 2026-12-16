package background

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPlaybackCheckpointResumesAndCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var watching atomic.Bool
		check := Playback(watching.Load).Checkpoint(ctx)
		require.NoError(t, check())
		watching.Store(true)
		time.Sleep(time.Second)
		done := make(chan error, 1)
		go func() { done <- check() }()
		synctest.Wait()
		require.Empty(t, done)
		watching.Store(false)
		require.NoError(t, <-done)
		time.Sleep(time.Second)
		watching.Store(true)
		go func() { done <- check() }()
		synctest.Wait()
		require.Empty(t, done)
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
	})
}
