package gamelibrary

import (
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

// Set TATERPAK_TEST_SHARE to exercise a real SMB mount. Only operate on
// generated test data inside a new, private directory on that mount.
func TestManagedShareRoundTrip(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	root := t.TempDir()
	dir := t.TempDir()
	if share := os.Getenv("TATERPAK_TEST_SHARE"); share != "" {
		work, err := os.MkdirTemp(share, ".tpak-test-")
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, os.RemoveAll(work)) })
		root = work
	}
	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "32"}}
	content := strings.Repeat("synthetic NES sample", 7200)
	const rel = "nintendo/famicom/Fixture (USA).nes"
	fixture(t, root, rel, content)
	original := filepath.Join(root, rel)
	backup := filepath.Join(root, backupDir, rel)
	pak := filepath.Join(root, targetName(rel))
	// SMB metadata can settle asynchronously just after a new file is closed.
	aged := time.Now().Add(-time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(original, aged, aged))
	read := func(filename string) string {
		t.Helper()
		b, err := os.ReadFile(filename)
		require.NoError(t, err)
		return string(b)
	}
	scanOne := func() (*Index, Game) {
		t.Helper()
		idx, err := Scan(cfg)
		require.NoError(t, err)
		require.Len(t, idx.Catalog.Games, 1)
		idx.managed = &management{}
		return idx, idx.Catalog.Games[0]
	}
	var rec managedGame
	save := func(next managedGame) error { rec = next; return nil }
	fail := errors.New("cannot persist record")
	broken := func(managedGame) error { return fail }
	idx, g := scanOne()
	require.ErrorIs(t, idx.convert(t.Context(), dir, g, rec, broken, nil), fail)
	require.Equal(t, content, read(original))
	require.NoFileExists(t, pak)
	require.NoFileExists(t, backup)
	// Refresh file metadata after rollback on a copy-only share.
	for _, discard := range []bool{false, true} {
		_ = read(original)
		idx, g = scanOne()
		require.NoError(t, idx.convert(t.Context(), dir, g, rec, save, nil))
		require.NoFileExists(t, original)
		require.Equal(t, content, read(backup))
		require.FileExists(t, pak)
		idx, g = scanOne()
		fileID := g.Files[0].ID
		require.True(t, idx.IsPacked(fileID))
		// A newly added game with the old name must survive a restore.
		fixture(t, root, rel, "other")
		require.ErrorIs(t, idx.recoverGame(t.Context(), dir, rec, true, save), os.ErrExist)
		require.Equal(t, "other", read(original))
		require.NoError(t, os.Remove(original))
		if discard {
			require.NoError(t, idx.recoverGame(t.Context(), dir, rec, false, save))
			require.NoFileExists(t, backup)
			require.FileExists(t, pak)
		} else {
			require.ErrorIs(t, idx.recoverGame(t.Context(), dir, rec, true, broken), fail)
			require.NoFileExists(t, original)
			require.Equal(t, content, read(backup))
			require.FileExists(t, pak)
		}
		require.NoError(t, idx.recoverGame(t.Context(), dir, rec, true, save))
		require.NoFileExists(t, pak)
		require.NoFileExists(t, backup)
		require.Equal(t, content, read(original))
		// The live catalog still has the pre-restore metadata until the next scan.
		f, _, err := idx.Download(t.Context(), fileID, nil)
		require.NoError(t, err)
		b, err := io.ReadAll(f)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		require.Equal(t, content, string(b))
	}
	require.Equal(t, 2, rec.Restores)
}
