package taterpak

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPackProgressOutput(t *testing.T) {
	var reports []PackProgress
	output := &packProgressOutput{report: func(p PackProgress) { reports = append(reports, p) }}
	for _, chunk := range []string{
		"diagnostic\nTPAK-PROG",
		"RESS encoding 5 10 1 2\nTPAK-PROGRESS encoding 11 10 2 2\nTPAK-PROGRESS ",
		"verifying 0 0 2 2\n",
	} {
		n, err := output.Write([]byte(chunk))
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
	}
	require.Equal(t, []PackProgress{
		{Phase: "encoding", Done: 5, Total: 10, Member: 1, Members: 2},
		{Phase: "verifying", Member: 2, Members: 2},
	}, reports)
}

func TestPackReportsEncodedBytes(t *testing.T) {
	if !Available() {
		t.Skip("build taterpak-worker to run native integration tests")
	}
	source := t.TempDir()
	out, err := os.OpenRoot(t.TempDir())
	require.NoError(t, err)
	defer out.Close()
	// Two copies of the same full block and a short tail all count toward
	// progress, even when the full blocks share a single encoded stream.
	data := bytes.Repeat([]byte("game"), blockSize/2+17)
	require.NoError(t, os.WriteFile(filepath.Join(source, "Game.bin"), data, 0600))
	var reports []PackProgress
	_, _, err = PackWithProgress(t.Context(), source, []string{"Game.bin"}, out, Options{Mode: "fast"}, Metadata{}, func(p PackProgress) {
		reports = append(reports, p)
	})
	require.NoError(t, err)
	require.NotEmpty(t, reports)
	require.Contains(t, reports, PackProgress{Phase: "encoding", Total: uint64(len(data)), Member: 1, Members: 1})
	require.Contains(t, reports, PackProgress{
		Phase: "encoding", Done: uint64(len(data)), Total: uint64(len(data)), Member: 1, Members: 1,
	})
	require.Contains(t, reports, PackProgress{Phase: "verifying", Member: 1, Members: 1})
	require.FileExists(t, filepath.Join(out.Name(), "Game.tpak"))
}
