package gamelibrary

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func settle(t *testing.T, l *Library) Dashboard {
	t.Helper()
	require.Eventually(t, func() bool { d := l.Dashboard(); return !d.Running && !d.Packing.Running }, 8*time.Second, 5*time.Millisecond)
	d := l.Dashboard()
	require.Empty(t, d.Failure)
	return d
}

func TestLegacyAutomaticPackingSettingsAreIgnored(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	const sample = "Game contents"
	require.NoError(t, store(filepath.Join(dir, "settings.json"), map[string]any{
		"root": root, "automatic": true,
		"taterpak": map[string]any{"autoSystems": []string{"*"}, "mode": "fast"},
	}))
	// Watch state from an old server must no longer participate in scanning.
	fixture(t, dir, "taterpak/watch.json", "obsolete watch state")
	fixture(t, root, "NES/First.nes", sample)

	var l Library
	defer l.Paks.Close()
	require.True(t, l.StartBackground(t.Context(), dir, nil))
	require.Equal(t, 1, settle(t, &l).Games)

	fixture(t, root, "NES/New.nes", sample)
	stamp := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(root, "NES"), stamp, stamp))
	d := advanceCheck(t, &l, dir)
	require.Equal(t, 2, d.Games)
	require.Zero(t, d.Archives)
	require.Empty(t, d.Packing.Operation)
	require.FileExists(t, filepath.Join(root, "NES/New.nes"))
	require.NoDirExists(t, filepath.Join(root, backupDir))
	encoded, err := json.Marshal(d.Settings)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "autoSystems")
	if taterpak.Available() {
		require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{
			Action: "manage", System: "nes", Revision: d.PackingRevision,
		}))
		d = settle(t, &l)
		require.Equal(t, 2, d.Packing.Packed)
		require.FileExists(t, filepath.Join(root, "NES/New.tpak"))
		require.FileExists(t, filepath.Join(root, backupDir, "NES/New.nes"))
	}
}

func TestManagedBatchScopesAndRecovery(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	game := strings.Repeat("stable game", 1000)
	fixture(t, root, "NES/First.nes", game)
	const tiny = "too small"
	fixture(t, root, "NES/Tiny.nes", tiny)
	fixture(t, root, "SNES/Other.sfc", game)
	fixture(t, root, "PSX/Pair.bin", game)
	fixture(t, root, "PSX/Pair.cue", "FILE \"Pair.bin\" BINARY\n TRACK 01 MODE2/2352\n")
	var l Library
	defer l.Paks.Close()
	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}
	require.True(t, l.Start(dir, &cfg))
	settle(t, &l)
	run := func(action, system string) Packing {
		require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: action, System: system, DeleteOriginals: cfg.TaterPak.DeleteOriginals, Revision: l.Dashboard().PackingRevision}))
		return settle(t, &l).Packing
	}
	original, _ := l.Snapshot()
	checkDownload := func(snapshot *Index, id string) {
		t.Helper()
		r, _, err := snapshot.Download(t.Context(), id, &l.Paks)
		require.NoError(t, err)
		defer r.Close()
		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, game, string(data))
	}
	p := run("manage", "nes")
	require.Empty(t, p.Failure)
	checkDownload(original, original.Catalog.Games[0].Files[0].ID)
	require.Equal(t, 2, p.Packed)
	require.Zero(t, p.Skipped)
	require.NoFileExists(t, filepath.Join(root, "NES/Tiny.nes"))
	require.FileExists(t, filepath.Join(root, backupDir, "NES/Tiny.nes"))
	tinyArchive, err := os.Stat(filepath.Join(root, "NES/Tiny.tpak"))
	require.NoError(t, err)
	require.Greater(t, tinyArchive.Size(), int64(len(tiny)))
	require.FileExists(t, filepath.Join(root, "SNES/Other.sfc"))
	p = run("manage", "*")
	require.Empty(t, p.Failure)
	require.Equal(t, 2, p.Packed)
	require.FileExists(t, filepath.Join(root, backupDir, "PSX/Pair.bin"))
	require.FileExists(t, filepath.Join(root, backupDir, "PSX/Pair.cue"))
	require.Equal(t, 4, l.Dashboard().Archives)
	fixture(t, root, "PSX/Pair.cue", "occupied")
	p = run("restore", "psx")
	require.Equal(t, 1, p.Failed)
	require.NoFileExists(t, filepath.Join(root, "PSX/Pair.bin"))
	require.FileExists(t, filepath.Join(root, "PSX/Pair.tpak"))
	require.FileExists(t, filepath.Join(root, backupDir, "PSX/Pair.bin"))
	require.NoError(t, os.Remove(filepath.Join(root, "PSX/Pair.cue")))
	p = run("restore", "psx")
	require.Empty(t, p.Failure)
	require.FileExists(t, filepath.Join(root, "PSX/Pair.bin"))
	p = run("discard", "snes")
	require.Empty(t, p.Failure)
	require.NoFileExists(t, filepath.Join(root, backupDir, "SNES/Other.sfc"))
	require.FileExists(t, filepath.Join(root, "SNES/Other.tpak"))
	prior, _ := l.Snapshot()
	p = run("restore", "snes")
	require.Empty(t, p.Failure)
	checkDownload(prior, hash(root+"\x00SNES/Other.sfc"))
	contents, err := os.ReadFile(filepath.Join(root, "SNES/Other.sfc"))
	require.NoError(t, err)
	require.Equal(t, game, string(contents))
	cfg.TaterPak.DeleteOriginals = true
	require.True(t, l.Start(dir, &cfg))
	settle(t, &l)
	require.Error(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "snes", Revision: l.Dashboard().PackingRevision}))
	require.FileExists(t, filepath.Join(root, "SNES/Other.sfc"))
	p = run("manage", "snes")
	require.Empty(t, p.Failure)
	require.NoFileExists(t, filepath.Join(root, backupDir, "SNES/Other.sfc"))
	require.NoFileExists(t, filepath.Join(root, "SNES/Other.sfc"))
	require.FileExists(t, filepath.Join(root, "SNES/Other.tpak"))
	// A corrupted archive must block backup deletion.
	filename := filepath.Join(root, "NES/First.tpak")
	packed, err := os.ReadFile(filename)
	require.NoError(t, err)
	packed[len(packed)-1] ^= 1
	require.NoError(t, os.WriteFile(filename, packed, 0600))
	p = run("discard", "nes")
	require.Equal(t, 1, p.Failed)
	require.FileExists(t, filepath.Join(root, backupDir, "NES/First.nes"))
}

func TestManagedRollback(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root := t.TempDir()
	fixture(t, root, "NES/Demo.nes", strings.Repeat("small", 2000))
	idx, err := Scan(Settings{Root: root})
	require.NoError(t, err)
	failure := errors.New("cannot persist history")
	err = idx.convert(t.Context(), t.TempDir(), idx.Catalog.Games[0], managedGame{}, func(managedGame) error { return failure }, nil)
	require.ErrorIs(t, err, failure)
	require.FileExists(t, filepath.Join(root, "NES/Demo.nes"))
	require.NoFileExists(t, filepath.Join(root, "NES/Demo.tpak"))
	require.NoFileExists(t, filepath.Join(root, backupDir, "NES/Demo.nes"))
}

func TestManagedBackupIsPrivate(t *testing.T) {
	root, bios := t.TempDir(), t.TempDir()
	fixture(t, root, backupDir+"/NES/Test.nes", "hidden")
	fixture(t, bios, backupDir+"/NES/Test.bin", "hidden")
	idx, err := Scan(Settings{Root: root, BIOS: bios})
	require.NoError(t, err)
	require.Empty(t, idx.Catalog.Games)
	require.Empty(t, idx.Catalog.BIOS)
	_, err = Scan(Settings{Root: filepath.Join(root, backupDir, "NES")})
	require.Error(t, err)
	_, err = Scan(Settings{Root: root, BIOS: filepath.Join(bios, backupDir)})
	require.Error(t, err)
}

func TestManagedConfirmDuringScan(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	dir, root := t.TempDir(), t.TempDir()
	var l Library
	defer l.Paks.Close()
	fixture(t, root, "SNES/First.sfc", strings.Repeat("first", 2000))
	require.True(t, l.Start(dir, &Settings{Root: root, Automatic: true}))
	initial := settle(t, &l).PackingRevision
	req := ManagementRequest{Action: "manage", System: "snes", Revision: initial}
	require.NotEmpty(t, initial)
	require.True(t, l.StartBackground(t.Context(), dir, nil))
	require.Equal(t, initial, settle(t, &l).PackingRevision)
	fixture(t, root, "SNES/Second.sfc", strings.Repeat("second", 2000))
	require.True(t, l.StartBackground(t.Context(), dir, nil))
	require.NotEqual(t, initial, settle(t, &l).PackingRevision)
	require.ErrorContains(t, l.Manage(t.Context(), dir, req), "library changed")
	require.False(t, l.Dashboard().Packing.Running)
	require.FileExists(t, filepath.Join(root, "SNES/First.sfc"))
	require.FileExists(t, filepath.Join(root, "SNES/Second.sfc"))
}
