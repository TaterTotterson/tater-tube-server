package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGamePlaybackSessionOrderingAndExpiry(t *testing.T) {
	var tracker gamePlaybackTracker
	now := time.Now()
	first := gamePlaybackReport{SessionID: "first", StartedAtMS: 1000, State: "playing"}
	second := gamePlaybackReport{SessionID: "second", StartedAtMS: 2000, State: "playing", ElapsedSeconds: 45}
	tracker.update("one", first, now)
	tracker.update("two", first, now)
	tracker.update("one", second, now.Add(time.Second))

	first.State = "stopped"
	tracker.update("one", first, now.Add(2*time.Second))
	current, ok := tracker.active("one", now.Add(2*time.Second))
	require.True(t, ok)
	require.Equal(t, "second", current.SessionID)
	require.Equal(t, 46*time.Second, now.Add(2*time.Second).Sub(current.playStarted))

	_, ok = tracker.active("two", now.Add(gamePlaybackTimeout))
	require.False(t, ok)
	tracker.update("one", second, now.Add(30*time.Second))
	_, ok = tracker.active("one", now.Add(gamePlaybackTimeout))
	require.True(t, ok)
	stopped := second
	stopped.State = "stopped"
	tracker.update("one", stopped, now.Add(91*time.Second))
	tracker.update("one", second, now.Add(92*time.Second))
	_, ok = tracker.active("one", now.Add(92*time.Second))
	require.False(t, ok)
}
