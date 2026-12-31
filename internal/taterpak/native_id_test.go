package taterpak

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativePlatformIDInPackedArchive(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	for _, tc := range []struct {
		name, filename, system, kind, id string
		data                             []byte
	}{
		{name: "3DS header", filename: "Sample.3ds", system: "3ds", kind: "title_id",
			id: "0004000000030700", data: func() []byte {
				data := make([]byte, 0x200)
				copy(data[0x100:], "NCSD")
				copy(data[0x108:], []byte{0x00, 0x07, 0x03, 0x00, 0x00, 0x00, 0x04, 0x00})
				return data
			}()},
		{name: "Xbox title", filename: "Sample.bin", system: "xbox", kind: "title_id",
			id: "4D530021", data: []byte("xbox game")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := t.TempDir()
			dest := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(source, tc.filename), tc.data, 0600))
			out, err := os.OpenRoot(dest)
			require.NoError(t, err)
			defer out.Close()
			meta := Metadata{System: tc.system}
			if tc.system == "xbox" {
				meta.NativeIDType, meta.NativeID = tc.kind, tc.id
			}
			_, _, err = PackWithMetadata(t.Context(), source, []string{tc.filename}, out, Options{}, meta)
			require.NoError(t, err)
			archive, err := Inspect(t.Context(), dest, "Sample.tpak")
			require.NoError(t, err)
			require.Equal(t, tc.kind, archive.Metadata.NativeIDType)
			require.Equal(t, tc.id, archive.Metadata.NativeID)
			require.NoError(t, archive.Verify(t.Context()))
		})
	}
}
