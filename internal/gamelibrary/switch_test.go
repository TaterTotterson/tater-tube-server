package gamelibrary

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestManagedSwitchRequiresKeys(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	for _, name := range []string{"Game.NSP", "Cart.xci", "Compressed.nsz", "Card.xcz"} {
		fixture(t, root, "nintendo/switch/"+name, "package fixture")
	}
	cfg := Settings{Root: root, TaterPak: taterpak.Options{DeleteOriginals: true}}
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	require.Equal(t, 4, d.Storage[0].Eligible)
	req := ManagementRequest{Action: "manage", System: "switch", Revision: d.PackingRevision, DeleteOriginals: true}
	for _, keyPath := range []string{"", filepath.Join(dir, "absent.keys"), dir} {
		t.Setenv("TATERPAK_SWITCH_KEYS", keyPath)
		require.ErrorIs(t, l.Manage(t.Context(), dir, req), taterpak.ErrSwitchKeys)
	}
	require.Empty(t, l.Dashboard().Packing.Operation)
	require.NoDirExists(t, filepath.Join(root, backupDir))
	idx, _ := l.Snapshot()
	for _, g := range idx.Catalog.Games {
		f := g.Files[0]
		r, meta, err := idx.Download(t.Context(), f.ID, &l.Paks)
		require.NoError(t, err)
		require.Equal(t, f.Name, meta.Name)
		got, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		require.Equal(t, "package fixture", string(got))
	}
}

func TestManagedSwitch2Packing(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	t.Setenv("TATERPAK_SWITCH_KEYS", filepath.Join(dir, "absent.keys"))
	const prefix = "nintendo/switch2/"
	const blockBytes = 32 << 20
	const nupHeader = "NUP\x01\x80\x00\x01\x00\x80\x00\x00\x00"
	data := make([]byte, 2*blockBytes+113)
	copy(data, nupHeader)
	copy(data[blockBytes-8:], "first block boundary")
	copy(data[2*blockBytes-8:], "final block boundary")
	require.NoError(t, os.MkdirAll(filepath.Join(root, prefix), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, prefix+"Manual.NUP"), data, 0600))
	fixture(t, root, prefix+"Extras.zip", "unrelated archive")

	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "64"}}
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	require.Equal(t, 1, d.Games)
	require.Equal(t, 1, d.Storage[0].Eligible)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{
		Action: "manage", System: "switch2", Revision: d.PackingRevision,
	}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.Equal(t, 1, d.Packing.Packed)
	require.Equal(t, "fast", d.Packing.Mode)
	a, err := taterpak.Inspect(t.Context(), root, prefix+"Manual.tpak")
	require.NoError(t, err)
	require.EqualValues(t, blockBytes, a.BlockSize)
	require.Equal(t, "switch2", a.Metadata.System)
	require.Equal(t, "Manual.NUP", a.Members[0].Name)
	require.Equal(t, "none", a.Members[0].Reconstruction)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(data)), a.Members[0].SHA256)
	idx, _ := l.Snapshot()
	member := idx.Catalog.Games[0].Files[0]
	download, meta, err := idx.Download(t.Context(), member.ID, &l.Paks)
	require.NoError(t, err)
	require.Equal(t, "Manual.NUP", meta.Name)
	offset := blockBytes - 12
	got := make([]byte, 64)
	n, err := download.ReadAt(got, int64(offset))
	require.NoError(t, err)
	require.Equal(t, len(got), n)
	require.Equal(t, data[offset:offset+n], got)
	require.NoError(t, download.Close())
	require.Zero(t, l.Paks.Stats().Disk)
}

// A user-owned NSZ exercises the format change and preserves its exact source
// in the private backup when the server is configured to keep originals.
func TestManagedNSZOriginalBackup(t *testing.T) {
	sample := os.Getenv("TATERPAK_TEST_SWITCH_NSZ")
	keys := os.Getenv("TATERPAK_TEST_SWITCH_KEYS")
	if sample == "" || keys == "" || !taterpak.Available() {
		t.Skip("set TATERPAK_TEST_SWITCH_NSZ and TATERPAK_TEST_SWITCH_KEYS with the worker installed")
	}
	t.Setenv("TATERPAK_SWITCH_KEYS", keys)
	root, dir := t.TempDir(), t.TempDir()
	name := filepath.Base(sample)
	rel := "nintendo/switch/" + name
	input, err := os.Open(sample)
	require.NoError(t, err)
	defer input.Close()
	expected := sha256.New()
	dest := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0700))
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = io.Copy(file, io.TeeReader(input, expected))
	require.NoError(t, err)
	require.NoError(t, file.Close())

	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &cfg))
	settle(t, &l)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "switch", Revision: l.Dashboard().PackingRevision}))
	require.Eventually(t, func() bool { return !l.Dashboard().Packing.Running }, 4*time.Minute, 100*time.Millisecond)
	d := l.Dashboard()
	require.Empty(t, d.Packing.Failure)
	require.EqualValues(t, 1, d.Packing.Packed)
	require.NoFileExists(t, dest)
	backup := filepath.Join(root, backupDir, rel)
	backed, err := os.Open(backup)
	require.NoError(t, err)
	actual := sha256.New()
	_, err = io.Copy(actual, backed)
	require.NoError(t, err)
	require.NoError(t, backed.Close())
	require.Equal(t, fmt.Sprintf("%x", expected.Sum(nil)), fmt.Sprintf("%x", actual.Sum(nil)))

	idx, _ := l.Snapshot()
	items := idx.ManagedItems("switch")
	require.Len(t, items, 1)
	require.True(t, items[0].Packed)
	require.True(t, items[0].Backup)
	require.True(t, strings.HasSuffix(strings.ToLower(items[0].Name), ".nsp"))
	member := idx.Catalog.Games[0].Files[0]
	r, meta, err := idx.Download(t.Context(), member.ID, &l.Paks)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(strings.ToLower(meta.Name), ".nsp"))
	_, err = io.Copy(io.Discard, r)
	require.NoError(t, err)
	require.NoError(t, r.Close())

	// The same archive remains restorable to NSP if its original backup is gone.
	archiveRel := targetName(rel)
	archiveFile, err := os.Open(filepath.Join(root, archiveRel))
	require.NoError(t, err)
	defer archiveFile.Close()
	otherRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(otherRoot, filepath.Dir(archiveRel)), 0700))
	archiveCopy, err := os.OpenFile(filepath.Join(otherRoot, archiveRel), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = io.Copy(archiveCopy, archiveFile)
	require.NoError(t, err)
	require.NoError(t, archiveCopy.Close())
	withoutBackup := idx.managed.records[items[0].ID]
	withoutBackup.Backup = false
	other := &Index{Settings: Settings{Root: otherRoot}}
	require.NoError(t, other.recoverGame(t.Context(), t.TempDir(), withoutBackup, true, func(managedGame) error { return nil }))
	expanded, err := os.Open(filepath.Join(otherRoot, "nintendo/switch", member.Name))
	require.NoError(t, err)
	actual.Reset()
	_, err = io.Copy(actual, expanded)
	require.NoError(t, err)
	require.NoError(t, expanded.Close())
	require.Equal(t, member.Version, fmt.Sprintf("%x", actual.Sum(nil)))

	// Restart so history and backup verification are loaded from disk.
	var restarted Library
	defer restarted.Paks.Close()
	require.True(t, restarted.Start(dir, &cfg))
	settle(t, &restarted)
	items = func() []ManagedItem { i, _ := restarted.Snapshot(); return i.ManagedItems("switch") }()
	require.Len(t, items, 1)
	require.True(t, items[0].Backup)
	require.NoError(t, restarted.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: "switch", ID: items[0].ID, Revision: restarted.Dashboard().PackingRevision}))
	require.Eventually(t, func() bool { return !restarted.Dashboard().Packing.Running }, time.Minute, 100*time.Millisecond)
	require.Empty(t, restarted.Dashboard().Packing.Failure)
	require.FileExists(t, dest)
	require.NoFileExists(t, backup)
	require.NoFileExists(t, filepath.Join(root, archiveRel))
	restored, err := os.Open(dest)
	require.NoError(t, err)
	actual.Reset()
	_, err = io.Copy(actual, restored)
	require.NoError(t, err)
	require.NoError(t, restored.Close())
	require.Equal(t, fmt.Sprintf("%x", expected.Sum(nil)), fmt.Sprintf("%x", actual.Sum(nil)))
}

func TestManagedSwitchExpandedNameCollision(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	keys := filepath.Join(dir, "prod.keys")
	require.NoError(t, os.WriteFile(keys, []byte("fixture for the preflight only"), 0600))
	t.Setenv("TATERPAK_SWITCH_KEYS", keys)
	fixture(t, root, "nintendo/switch/Game.nsz", "compressed source")
	fixture(t, root, "nintendo/switch/Game.NSP", "existing playable package")
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &Settings{Root: root}))
	settle(t, &l)
	idx, _ := l.Snapshot()
	for _, g := range idx.Catalog.Games {
		if !strings.EqualFold(g.Files[0].Name, "Game.nsz") {
			continue
		}
		err := idx.convert(t.Context(), dir, g, managedGame{}, func(managedGame) error { return nil }, nil)
		require.True(t, errors.Is(err, errUnchanged))
		require.FileExists(t, filepath.Join(root, "nintendo/switch/Game.nsz"))
		require.NoFileExists(t, filepath.Join(root, "nintendo/switch/Game.tpak"))
		return
	}
	t.Fatal("NSZ game missing from catalog")
}
