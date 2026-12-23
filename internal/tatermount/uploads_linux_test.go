package tatermount

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestROMShareUploadsIntoSystemFolders(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "NES"), 0755))
	require.NoError(t, os.Mkdir(filepath.Join(root, ".TaterPak-Incoming"), 0700))
	legacy := filepath.Join(root, ".TaterPak-Incoming", "Waiting.nes")
	require.NoError(t, os.WriteFile(legacy, []byte("old upload"), 0600))
	v := &View{Root: root, Cache: &taterpak.Store{}, uploads: true}
	defer v.Cache.Close()

	d, err := v.list(t.Context(), ".")
	require.NoError(t, err)
	require.Equal(t, []string{"NES"}, d.names)

	const rel = "NES/Game.nes"
	h, _, err := v.createUpload(t.Context(), rel, os.O_WRONLY)
	require.NoError(t, err)
	_, errno := h.Write(t.Context(), []byte("new ROM"), 0)
	require.Zero(t, errno)
	require.Zero(t, h.Flush(t.Context()))
	require.Zero(t, h.Release(t.Context()))

	_, _, err = v.createUpload(t.Context(), "NES/game.nes", os.O_WRONLY)
	require.ErrorIs(t, err, os.ErrExist)
	data, err := os.ReadFile(filepath.Join(root, rel))
	require.NoError(t, err)
	require.Equal(t, "new ROM", string(data))
	data, err = os.ReadFile(legacy)
	require.NoError(t, err)
	require.Equal(t, "old upload", string(data))
}

func TestROMSharePublishesVerifiedArchiveUploads(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, source, packed := t.TempDir(), t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "NES"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(source, "Demo.nes"), []byte("archive contents"), 0600))
	out, err := os.OpenRoot(packed)
	require.NoError(t, err)
	defer out.Close()
	_, _, err = taterpak.Pack(t.Context(), source, []string{"Demo.nes"}, out, taterpak.Options{Mode: "fast"})
	require.NoError(t, err)
	archive, err := os.ReadFile(filepath.Join(packed, "Demo.tpak"))
	require.NoError(t, err)
	v := &View{Root: root, Cache: &taterpak.Store{}, uploads: true}
	defer v.Cache.Close()

	start := func(name string, data []byte) *uploadHandle {
		t.Helper()
		h, _, err := v.createUpload(t.Context(), name, os.O_WRONLY)
		require.NoError(t, err)
		n, errno := h.Write(t.Context(), data, 0)
		require.Zero(t, errno)
		require.EqualValues(t, len(data), n)
		require.NoFileExists(t, filepath.Join(root, name))
		return h
	}
	broken := start("NES/Broken.tpak", archive[:len(archive)/2])
	require.NotZero(t, broken.Flush(t.Context()))
	require.Zero(t, broken.Release(t.Context()))
	require.NoFileExists(t, filepath.Join(root, "NES", "Broken.tpak"))
	require.NoFileExists(t, filepath.Join(root, broken.staged))

	good := start("NES/Demo.tpak", archive)
	_, _, err = v.createUpload(t.Context(), "NES/demo.tpak", os.O_WRONLY)
	require.ErrorIs(t, err, os.ErrExist)
	require.Zero(t, good.Flush(t.Context()))
	require.Zero(t, good.Flush(t.Context()))
	_, errno := good.Write(t.Context(), []byte("change"), 0)
	require.Equal(t, syscall.EROFS, errno)
	require.Zero(t, good.Release(t.Context()))
	require.FileExists(t, filepath.Join(root, "NES", "Demo.tpak"))
	require.NoFileExists(t, filepath.Join(root, good.staged))

	duplicate := start("NES/Duplicate.tpak", archive)
	require.Equal(t, syscall.EEXIST, duplicate.Flush(t.Context()))
	require.Zero(t, duplicate.Release(t.Context()))
	require.NoFileExists(t, filepath.Join(root, "NES", "Duplicate.tpak"))
	_, _, err = v.createUpload(t.Context(), "NES/demo.nes", os.O_WRONLY)
	require.ErrorIs(t, err, os.ErrExist)

	d, err := v.list(t.Context(), "NES")
	require.NoError(t, err)
	require.Equal(t, []string{"Demo.nes"}, d.names)
	restored, err := v.open(t.Context(), "NES/Demo.nes", d.files["Demo.nes"])
	require.NoError(t, err)
	defer restored.Close()
	data, err := io.ReadAll(restored)
	require.NoError(t, err)
	require.Equal(t, "archive contents", string(data))
}
