package taterpak

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Exercise the SMB fallback even on hosts where hard links are available.
func TestCopyExclusive(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	body := bytes.Repeat([]byte("generated test archive"), 5000)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source"), body, 0600))
	info, err := root.Lstat("source")
	require.NoError(t, err)
	published, err := copyExclusive(t.Context(), root, "source", "copy", info)
	require.NoError(t, err)
	require.False(t, os.SameFile(info, published))
	data, err := root.ReadFile("copy")
	require.NoError(t, err)
	require.Equal(t, body, data)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "taken"), []byte("existing"), 0600))
	_, err = copyExclusive(t.Context(), root, "source", "taken", info)
	require.ErrorIs(t, err, fs.ErrExist)
	data, err = root.ReadFile("taken")
	require.NoError(t, err)
	require.Equal(t, "existing", string(data))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = copyExclusive(ctx, root, "source", "canceled", info)
	require.ErrorIs(t, err, context.Canceled)
	require.NoFileExists(t, filepath.Join(dir, "canceled"))
	data, err = root.ReadFile("source")
	require.NoError(t, err)
	require.Equal(t, body, data)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "source"), []byte("changed"), 0600))
	_, err = copyExclusive(t.Context(), root, "source", "changed", info)
	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(dir, "changed"))
}
