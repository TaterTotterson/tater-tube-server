package tatermount

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestShareProjection(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build taterpak-worker first")
	}
	root, src := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "Demo.nes"), []byte("packed bytes"), 0600))
	out, err := os.OpenRoot(root)
	require.NoError(t, err)
	defer out.Close()
	_, _, err = taterpak.Pack(t.Context(), src, []string{"Demo.nes"}, out, taterpak.Options{})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "Plain.nes"), []byte("plain bytes"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "Bad.tpak"), []byte("bad"), 0600))
	require.NoError(t, os.Symlink(filepath.Join(src, "Demo.nes"), filepath.Join(root, "Alias.nes")))
	var cache taterpak.Store
	defer cache.Close()
	v := &View{Root: root, Cache: &cache}
	d, err := v.list(t.Context(), ".")
	require.NoError(t, err)
	require.Equal(t, []string{"Demo.nes", "Plain.nes"}, d.names)
	require.Zero(t, cache.Stats().Entries)
	for _, name := range d.names {
		h, err := v.open(t.Context(), name, d.files[name])
		require.NoError(t, err)
		b, err := io.ReadAll(h)
		require.NoError(t, err)
		require.NoError(t, h.Close())
		require.Equal(t, map[string]string{"Demo.nes": "packed bytes", "Plain.nes": "plain bytes"}[name], string(b))
	}
	cache.Configure(taterpak.Options{Disabled: true})
	d, err = v.list(t.Context(), ".")
	require.NoError(t, err)
	require.Equal(t, []string{"Plain.nes"}, d.names)
	cache.Configure(taterpak.Options{})
	require.NoError(t, os.WriteFile(filepath.Join(root, "demo.nes"), []byte("original"), 0600))
	v = &View{Root: root, Cache: &cache}
	d, err = v.list(t.Context(), ".")
	require.NoError(t, err)
	require.Equal(t, []string{"Plain.nes", "demo.nes"}, d.names)
}
