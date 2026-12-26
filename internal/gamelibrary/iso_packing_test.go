package gamelibrary

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestXbox360ISOToGoDTPAK(t *testing.T) {
	if runtime.GOOS == "windows" || !taterpak.Available() {
		t.Skip("requires the native TaterPak worker and a POSIX converter stub")
	}
	converter := filepath.Join(t.TempDir(), "tater-iso2god")
	script := `#!/usr/bin/env python3
import pathlib, struct, sys
assert sys.argv[1] == '--trim'
assert pathlib.Path(sys.argv[2]).read_bytes() == b'synthetic Xbox 360 ISO'
folder = pathlib.Path(sys.argv[3]) / '1234ABCD' / '00007000'
folder.mkdir(parents=True)
header = bytearray(0xb000)
header[:4] = b'LIVE'
struct.pack_into('>I', header, 0x340, 0xad0e)
struct.pack_into('>I', header, 0x344, 0x7000)
struct.pack_into('>I', header, 0x360, 0x1234abcd)
struct.pack_into('<I', header, 0x3a0, 1)
struct.pack_into('>I', header, 0x3a4, 32)
(folder / 'ABCDEFFF').write_bytes(header)
data = folder / 'ABCDEFFF.data'
data.mkdir()
(data / 'Data0000').write_bytes(b'GoD data' * 1024)
`
	require.NoError(t, os.WriteFile(converter, []byte(script), 0700))
	t.Setenv("TATERPAK_ISO2GOD", converter)
	for _, deleteOriginals := range []bool{false, true} {
		t.Run(map[bool]string{false: "keep-iso", true: "delete-iso"}[deleteOriginals], func(t *testing.T) {
			root, dir := t.TempDir(), t.TempDir()
			const iso = "xbox360/Game.iso"
			fixture(t, root, iso, "synthetic Xbox 360 ISO")
			var lib Library
			defer lib.Paks.Close()
			cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast", DeleteOriginals: deleteOriginals}}
			require.True(t, lib.Start(dir, &cfg))
			dashboard := settle(t, &lib)
			idx, _ := lib.Snapshot()
			require.Len(t, idx.ManagedItems("xbox360"), 1)
			require.True(t, idx.ManagedItems("xbox360")[0].Eligible)
			require.Nil(t, idx.Xbox360GoD(hashStringGame(root, iso)))
			require.NoError(t, lib.Manage(t.Context(), dir, ManagementRequest{
				Action: "manage", System: "xbox360", Revision: dashboard.PackingRevision,
				DeleteOriginals: deleteOriginals,
			}))
			dashboard = settle(t, &lib)
			require.Empty(t, dashboard.Packing.Failure)
			require.Equal(t, 1, dashboard.Packing.Packed)
			const header = "xbox360/Game [1234ABCD]/00007000/ABCDEFFF"
			require.FileExists(t, filepath.Join(root, targetName(header)))
			require.FileExists(t, filepath.Join(root, targetName(header+".data/Data0000")))
			if deleteOriginals {
				require.NoFileExists(t, filepath.Join(root, iso))
			} else {
				require.FileExists(t, filepath.Join(root, iso))
			}
			var restarted Library
			defer restarted.Paks.Close()
			require.True(t, restarted.Start(dir, &cfg))
			settle(t, &restarted)
			idx, _ = restarted.Snapshot()
			id := hashStringGame(root, header)
			files := idx.Xbox360GoD(id)
			require.Len(t, files, 2)
			require.Nil(t, idx.Xbox360GoD(hashStringGame(root, iso)))
			require.Len(t, idx.DownloadGoDArchives(id), 2)
			if !deleteOriginals {
				converted := false
				for _, item := range idx.ManagedItems("xbox360") {
					if item.Name == "Game.iso" {
						require.False(t, item.Eligible)
						require.True(t, item.Converted)
						converted = true
					}
				}
				require.True(t, converted)
			}
			handle, _, err := idx.OpenConsoleFile(t.Context(), files[1].ID, &restarted.Paks)
			require.NoError(t, err)
			data, err := io.ReadAll(handle)
			require.NoError(t, handle.Close())
			require.NoError(t, err)
			require.Equal(t, []byte("GoD data"), data[:8])
			require.Len(t, data, 8192)
		})
	}
}

func TestXbox360ISOConversionFailureKeepsSource(t *testing.T) {
	if runtime.GOOS == "windows" || !taterpak.Available() {
		t.Skip("requires the native TaterPak worker and a POSIX converter stub")
	}
	converter := filepath.Join(t.TempDir(), "tater-iso2god")
	require.NoError(t, os.WriteFile(converter, []byte("#!/bin/sh\nexit 1\n"), 0700))
	t.Setenv("TATERPAK_ISO2GOD", converter)
	root, dir := t.TempDir(), t.TempDir()
	const iso = "xbox360/Game.iso"
	fixture(t, root, iso, "synthetic Xbox 360 ISO")
	var lib Library
	defer lib.Paks.Close()
	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast", DeleteOriginals: true}}
	require.True(t, lib.Start(dir, &cfg))
	dashboard := settle(t, &lib)
	require.NoError(t, lib.Manage(t.Context(), dir, ManagementRequest{
		Action: "manage", System: "xbox360", Revision: dashboard.PackingRevision, DeleteOriginals: true,
	}))
	dashboard = settle(t, &lib)
	require.Equal(t, 1, dashboard.Packing.Failed)
	require.FileExists(t, filepath.Join(root, iso))
	require.NoFileExists(t, filepath.Join(root, targetName(iso)))
	idx, _ := lib.Snapshot()
	require.Len(t, idx.Catalog.Games, 1)
	require.Nil(t, idx.Xbox360GoD(hashStringGame(root, iso)))
}
