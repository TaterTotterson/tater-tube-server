package gamelibrary

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestPackingCancelAndRestart(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	src, store, scratch := t.TempDir(), t.TempDir(), t.TempDir()
	root := filepath.Join(src, "NES")
	require.NoError(t, os.Mkdir(root, 0755))
	first := filepath.Join(root, "A.nes")
	second := filepath.Join(root, "B.nes")
	require.NoError(t, os.WriteFile(first, []byte(strings.Repeat("first", 4096)), 0600))
	bytes := make([]byte, 4<<20)
	for i := range bytes {
		bytes[i] = byte(i*19 + 13)
	}
	require.NoError(t, os.WriteFile(second, bytes, 0600))
	var l Library
	defer l.Paks.Close()
	settings := Settings{Root: src, TaterPak: taterpak.Options{Mode: "64", Directory: scratch}}
	require.True(t, l.Start(store, &settings))
	require.Eventually(t, func() bool { return l.Dashboard().Games == 2 }, time.Second, time.Millisecond)
	start := func() error {
		return l.Manage(t.Context(), store, ManagementRequest{Action: "manage", System: "nes", Revision: l.Dashboard().PackingRevision})
	}
	require.NoError(t, start())
	require.Error(t, start())
	require.Eventually(t, func() bool { return l.Dashboard().Packing.Packed == 1 }, 10*time.Second, time.Millisecond)
	l.StopPacking()
	require.Eventually(t, func() bool { return !l.Dashboard().Packing.Running }, 5*time.Second, time.Millisecond)
	p := l.Dashboard().Packing
	require.True(t, p.Canceled)
	require.Equal(t, 1, p.Packed)
	a, err := os.ReadFile(filepath.Join(src, "NES/A.tpak"))
	require.NoError(t, err)
	require.Equal(t, byte(64), a[5])
	require.NoFileExists(t, filepath.Join(src, "NES/B.tpak"))
	require.FileExists(t, second)
	require.FileExists(t, filepath.Join(src, backupDir, "NES/A.nes"))
	settings.TaterPak.Mode = "fast"
	require.True(t, l.Start(store, &settings))
	require.Eventually(t, func() bool { return !l.Dashboard().Running }, time.Second, time.Millisecond)
	require.NoError(t, start())
	require.Eventually(t, func() bool { return !l.Dashboard().Packing.Running }, 10*time.Second, time.Millisecond)
	p = l.Dashboard().Packing
	require.Empty(t, p.Failure)
	require.Equal(t, 1, p.Packed)
	require.Equal(t, 0, p.Skipped)
	require.Equal(t, 1, p.Total)
	again, err := os.ReadFile(filepath.Join(src, "NES/A.tpak"))
	require.NoError(t, err)
	require.Equal(t, a, again)
	require.NoFileExists(t, second)
	require.FileExists(t, filepath.Join(root, "B.tpak"))
	data, err := os.ReadFile(filepath.Join(src, backupDir, "NES/B.nes"))
	require.NoError(t, err)
	require.Equal(t, sha256.Sum256(bytes), sha256.Sum256(data))
	files, err := os.ReadDir(scratch)
	require.NoError(t, err)
	require.Empty(t, files)
	require.Error(t, start())
}
