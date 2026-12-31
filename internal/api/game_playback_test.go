package api

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/stretchr/testify/require"
)

func TestSwitchPlaybackResolvesUnknownTitleAndRejectsBadIDs(t *testing.T) {
	s := &Server{}
	report := gamePlaybackReport{System: "switch", SwitchApplicationID: "0100D870045B6000"}
	require.True(t, s.resolveSwitchPlayback(&report))
	hash := sha256.Sum256([]byte("switch:0100D870045B6000"))
	require.Equal(t, hex.EncodeToString(hash[:]), report.GameID)
	require.Equal(t, "Switch 0100D870045B6000", report.Title)

	for _, id := range []string{"", "0", "0100D870045B600Z", "0000000000000000"} {
		invalid := gamePlaybackReport{System: "switch", SwitchApplicationID: id}
		if id == "" {
			require.True(t, s.resolveSwitchPlayback(&invalid))
		} else {
			require.False(t, s.resolveSwitchPlayback(&invalid))
		}
	}
	wrong := gamePlaybackReport{System: "nes", SwitchApplicationID: "0100D870045B6000"}
	require.False(t, s.resolveSwitchPlayback(&wrong))
}

func TestSwitchPlaybackMatchesScannedBaseGame(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nintendo", "switch", "base", "Fixture [0100D870045B6000][v0].nsp")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte("PFS0 fixture"), 0600))
	s := &Server{config: &Config{DataDir: t.TempDir()},
		configManager: &mockConfigManager{cfg: &config.Config{}}}
	defer s.games.Paks.Close()
	require.True(t, s.games.Start(s.gameDir(), &gamelibrary.Settings{Root: root}))
	require.Eventually(t, func() bool { return !s.games.Dashboard().Running }, 5*time.Second, time.Millisecond)
	idx, _ := s.games.Snapshot()
	var base gamelibrary.Game
	for _, game := range idx.Catalog.Games {
		if gamelibrary.SwitchBaseGame(game) {
			base = game
			break
		}
	}
	require.NotEmpty(t, base.ID)
	report := gamePlaybackReport{System: "switch", SwitchApplicationID: "0100D870045B6000", Title: "Local name"}
	require.True(t, s.resolveSwitchPlayback(&report))
	require.Equal(t, base.ID, report.GameID)
	require.Equal(t, base.Title, report.Title)
}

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
