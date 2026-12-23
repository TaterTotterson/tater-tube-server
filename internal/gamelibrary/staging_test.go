package gamelibrary

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCleanPackingStagingAfterInterruption(t *testing.T) {
	dir, library, scratch := t.TempDir(), t.TempDir(), t.TempDir()
	tx, err := beginChange(dir, library, scratch)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = tx.root.Close()
		_ = tx.lock.Close()
	})

	fixture(t, library, filepath.Join(tx.work, "partial.tpak"), "partial archive")
	fixture(t, tx.scratch, "staged.bin", "scratch")
	fixture(t, library, "NES/Game.nes", "original")
	fixture(t, library, filepath.Join(backupDir, "NES/Other.nes"), "backup")
	fixture(t, library, filepath.Join(backupDir, ".hold-original"), "held original")
	fixture(t, library, filepath.Join(backupDir, ".work-untracked", "Other.tpak"), "other work")
	fixture(t, scratch, ".taterpack-untracked", "other scratch")
	require.Error(t, CleanPackingStaging(dir))
	require.DirExists(t, tx.scratch)
	require.DirExists(t, filepath.Join(library, tx.work))

	// Simulate process exit without allowing finish to remove the files.
	require.NoError(t, tx.root.Close())
	require.NoError(t, tx.lock.Close())
	require.NoError(t, CleanPackingStaging(dir))
	require.NoError(t, CleanPackingStaging(dir))
	require.NoDirExists(t, tx.scratch)
	require.NoDirExists(t, filepath.Join(library, tx.work))
	require.NoFileExists(t, tx.journal)
	require.FileExists(t, filepath.Join(library, "NES/Game.nes"))
	require.FileExists(t, filepath.Join(library, backupDir, "NES/Other.nes"))
	require.FileExists(t, filepath.Join(library, backupDir, ".hold-original"))
	require.FileExists(t, filepath.Join(library, backupDir, ".work-untracked", "Other.tpak"))
	require.FileExists(t, filepath.Join(scratch, ".taterpack-untracked"))
}
