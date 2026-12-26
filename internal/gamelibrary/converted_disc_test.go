package gamelibrary

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/testsupport/ccifixture"
	"github.com/stretchr/testify/require"
)

func TestManagedCHDConversion(t *testing.T) {
	helper, err := exec.LookPath("chdman")
	if err != nil || !taterpak.Available() {
		t.Skip("install chdman and build the native worker")
	}
	for _, tc := range []struct {
		system, command, format, codec string
	}{
		{"psx", "createcd", "cue", "none"},
		{"psp", "createdvd", "iso", "none"},
		{"3do", "createcd", "cue", "cdlz"},
	} {
		t.Run(tc.system, func(t *testing.T) {
			if tc.command == "createdvd" {
				out, _ := exec.Command(helper, "help", tc.command).CombinedOutput()
				if !bytes.Contains(out, []byte("createdvd [options]")) {
					t.Skip("this chdman cannot create a DVD fixture")
				}
			}
			root, dir, staging := t.TempDir(), t.TempDir(), t.TempDir()
			data := make([]byte, 2048*128)
			copy(data[64:], "disc content")
			if tc.format == "cue" {
				fixture(t, staging, "Disc.cue", "FILE \"Disc.bin\" BINARY\n  TRACK 01 MODE1/2048\n    INDEX 01 00:00:00\n")
				fixture(t, staging, "Disc.bin", string(data))
			} else {
				fixture(t, staging, "Disc.iso", string(data))
			}
			chd := filepath.Join(root, tc.system, "Disc.CHD")
			require.NoError(t, os.MkdirAll(filepath.Dir(chd), 0700))
			cmd := exec.CommandContext(t.Context(), helper, tc.command, "-i", filepath.Join(staging, "Disc."+tc.format), "-o", chd, "-c", tc.codec)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", out)
			source, err := os.ReadFile(chd)
			require.NoError(t, err)
			cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}
			if tc.system == "3do" {
				cfg.TaterPak.Mode = "64"
			}
			var library Library
			defer library.Paks.Close()
			require.True(t, library.Start(dir, &cfg))
			d := settle(t, &library)
			require.Equal(t, 1, d.Storage[0].Eligible)
			require.NoError(t, library.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: tc.system, Revision: d.PackingRevision}))
			d = settle(t, &library)
			require.Empty(t, d.Packing.Failure)
			require.Equal(t, 1, d.Packing.Packed)
			require.EqualValues(t, len(source), d.Storage[0].Original)
			archiveRel := filepath.Join(tc.system, "Disc.tpak")
			if tc.system == "3do" {
				require.Greater(t, d.Storage[0].Compressed, int64(len(source)))
				require.Equal(t, "fast", d.Packing.Mode)
				archive, err := taterpak.Inspect(t.Context(), root, archiveRel)
				require.NoError(t, err)
				require.EqualValues(t, 32<<20, archive.BlockSize)
			} else {
				require.Less(t, d.Storage[0].Compressed, int64(len(source)))
			}
			require.NoFileExists(t, chd)

			var restarted Library
			defer restarted.Paks.Close()
			require.True(t, restarted.Start(dir, &cfg))
			d = settle(t, &restarted)
			require.EqualValues(t, len(source), d.Storage[0].Original)
			idx, _ := restarted.Snapshot()
			items := idx.ManagedItems(tc.system)
			require.Len(t, items, 1)
			require.Equal(t, "Disc."+tc.format, items[0].Name)
			require.True(t, items[0].Backup)
			for _, member := range idx.Catalog.Games[0].Files {
				reader, _, err := idx.Download(t.Context(), member.ID, &restarted.Paks)
				require.NoError(t, err)
				got, err := io.ReadAll(reader)
				require.NoError(t, err)
				require.NoError(t, reader.Close())
				if filepath.Ext(member.Name) == ".cue" {
					require.Contains(t, string(got), "FILE \"Disc.bin\" BINARY")
				} else {
					require.Equal(t, data, got)
				}
			}

			require.NoError(t, restarted.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: tc.system, Revision: d.PackingRevision}))
			d = settle(t, &restarted)
			require.Empty(t, d.Packing.Failure)
			restored, err := os.ReadFile(chd)
			require.NoError(t, err)
			require.Equal(t, source, restored)
			require.NoFileExists(t, filepath.Join(root, archiveRel))
		})
	}
}

func TestManagedCHDLeavesPlaylistsIntact(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "PSX/Disc1.chd", "first disc")
	fixture(t, root, "PSX/Disc2.chd", "second disc")
	fixture(t, root, "PSX/Playlist.m3u", "Disc1.chd\nDisc2.chd\n")
	idx, err := Scan(Settings{Root: root})
	require.NoError(t, err)
	require.Len(t, idx.Catalog.Games, 1)
	game := idx.Catalog.Games[0]
	require.Equal(t, "Playlist.m3u", game.Files[0].Name)
	require.Len(t, game.Files, 3)
	require.Empty(t, idx.manageable(game))
}

// A small single-part Stellar v2 image with the Xbox volume descriptor.
func stellarFixture() ([]byte, []byte) {
	const sector = 2048
	iso := make([]byte, 40*sector)
	magic := []byte("MICROSOFT*XBOX*MEDIA")
	copy(iso[32*sector:], magic)
	copy(iso[33*sector-20:], magic)
	binary.LittleEndian.PutUint32(iso[32*sector+20:], 34)
	binary.LittleEndian.PutUint32(iso[32*sector+24:], 100)
	for i := 0; i < sector; i++ {
		iso[34*sector+i] = byte(i)
	}
	count := len(iso) / sector
	container := make([]byte, 24+4*(count+1))
	copy(container, "CISO")
	binary.LittleEndian.PutUint32(container[4:], 24)
	binary.LittleEndian.PutUint64(container[8:], uint64(len(iso)))
	binary.LittleEndian.PutUint32(container[16:], sector)
	container[20], container[21] = 2, 2
	for i := range count {
		binary.LittleEndian.PutUint32(container[24+i*4:], uint32(len(container)/4))
		container = append(container, iso[i*sector:(i+1)*sector]...)
	}
	binary.LittleEndian.PutUint32(container[24+count*4:], uint32(len(container)/4))
	container = append(container, make([]byte, 1024-len(container)%1024)...)
	return container, iso
}

func TestManagedStellarCSOOriginalBackup(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	data, iso := stellarFixture()
	fixture(t, root, "microsoft/xbox/Disc.CsO", string(data))
	fixture(t, root, "microsoft/xbox/Unsupported.cso", strings.Repeat("not stellar", 8192))
	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}
	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	require.Equal(t, 2, d.Storage[0].Eligible)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "xbox", Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.EqualValues(t, 1, d.Packing.Packed)
	require.EqualValues(t, 1, d.Packing.Skipped)
	require.NoFileExists(t, filepath.Join(root, "microsoft/xbox/Disc.CsO"))
	backup, err := os.ReadFile(filepath.Join(root, backupDir, "microsoft/xbox/Disc.CsO"))
	require.NoError(t, err)
	require.Equal(t, data, backup)
	idx, _ := l.Snapshot()
	var packed ManagedItem
	for _, item := range idx.ManagedItems("xbox") {
		if item.Packed {
			packed = item
		}
	}
	require.Equal(t, "Disc.iso", packed.Name)
	require.True(t, packed.Backup)
	for _, g := range idx.Catalog.Games {
		if g.Files[0].Name != "Disc.iso" {
			continue
		}
		reader, meta, err := idx.Download(t.Context(), g.Files[0].ID, &l.Paks)
		require.NoError(t, err)
		require.Equal(t, "Disc.iso", meta.Name)
		got, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.NoError(t, reader.Close())
		require.Equal(t, iso, got)
		break
	}
	archiveRel := "microsoft/xbox/Disc.tpak"
	archive, err := os.ReadFile(filepath.Join(root, archiveRel))
	require.NoError(t, err)
	otherRoot := t.TempDir()
	fixture(t, otherRoot, archiveRel, string(archive))
	withoutBackup := idx.managed.records[packed.ID]
	withoutBackup.Backup = false
	other := &Index{Settings: Settings{Root: otherRoot}}
	require.NoError(t, other.recoverGame(t.Context(), t.TempDir(), withoutBackup, true, func(managedGame) error { return nil }))
	expanded, err := os.ReadFile(filepath.Join(otherRoot, "microsoft/xbox/Disc.iso"))
	require.NoError(t, err)
	require.Equal(t, iso, expanded)
	var restarted Library
	defer restarted.Paks.Close()
	require.True(t, restarted.Start(dir, &cfg))
	settle(t, &restarted)
	require.NoError(t, restarted.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: "xbox", ID: packed.ID, Revision: restarted.Dashboard().PackingRevision}))
	d = settle(t, &restarted)
	require.Empty(t, d.Packing.Failure)
	restored, err := os.ReadFile(filepath.Join(root, "microsoft/xbox/Disc.CsO"))
	require.NoError(t, err)
	require.True(t, bytes.Equal(data, restored))
	require.NoFileExists(t, filepath.Join(root, backupDir, "microsoft/xbox/Disc.CsO"))
}

func TestManagedSplitXboxCCI(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	_, iso := stellarFixture()
	cut := 33 * ccifixture.SectorSize
	sources := [][]byte{ccifixture.Encode(iso[:cut]), ccifixture.Encode(iso[cut:])}
	files := []string{"xbox/Disc.Name.1.CCI", "xbox/Disc.Name.2.cci"}
	for i, rel := range files {
		fixture(t, root, rel, string(sources[i]))
	}
	fixture(t, root, "xbox/Gap.1.cci", string(sources[0]))
	fixture(t, root, "xbox/Gap.3.cci", string(sources[1]))
	fixture(t, root, "xbox/Damaged.1.cci", string(sources[0]))
	fixture(t, root, "xbox/Damaged.2.cci", "not an Xbox CCI")
	fixture(t, root, "xbox/Nintendo.cci", strings.Repeat("not an Xbox CCI", 100))

	var l Library
	defer l.Paks.Close()
	require.True(t, l.Start(dir, &Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}))
	d := settle(t, &l)
	idx, _ := l.Snapshot()
	require.Len(t, idx.Catalog.Games, 1)
	require.Equal(t, "Disc.Name", idx.Catalog.Games[0].Title)
	require.Len(t, idx.Catalog.Games[0].Files, 2)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "xbox", Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.Equal(t, 1, d.Packing.Packed)
	idx, _ = l.Snapshot()
	game := idx.Catalog.Games[0]
	require.Equal(t, "Disc.Name.iso", game.Files[0].Name)
	require.True(t, idx.IsPacked(game.Files[0].ID))
	archive, err := taterpak.Inspect(t.Context(), root, "xbox/Disc.Name.tpak")
	require.NoError(t, err)
	require.EqualValues(t, len(sources[0])+len(sources[1]), archive.Metadata.SourceBytes)
	reader, _, err := idx.Download(t.Context(), game.Files[0].ID, &l.Paks)
	require.NoError(t, err)
	got, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, iso, got)
	for i, rel := range files {
		require.NoFileExists(t, filepath.Join(root, rel))
		backup, err := os.ReadFile(filepath.Join(root, backupDir, rel))
		require.NoError(t, err)
		require.Equal(t, sources[i], backup)
	}
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: "xbox", ID: game.ID, Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.NoFileExists(t, filepath.Join(root, "xbox/Disc.Name.tpak"))
	for i, rel := range files {
		restored, err := os.ReadFile(filepath.Join(root, rel))
		require.NoError(t, err)
		require.Equal(t, sources[i], restored)
	}
}

func TestManagedNKitPreservesInput(t *testing.T) {
	if !taterpak.Available() {
		t.Skip("build the native worker")
	}
	root, dir := t.TempDir(), t.TempDir()
	data := strings.Repeat("NKit source bytes", 20000)
	fixture(t, root, "GameCube/Game.nkit.iso", data)
	var l Library
	defer l.Paks.Close()
	cfg := Settings{Root: root, TaterPak: taterpak.Options{Mode: "fast"}}
	require.True(t, l.Start(dir, &cfg))
	d := settle(t, &l)
	require.Equal(t, 1, d.Storage[0].Eligible)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "manage", System: "gamecube", Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	require.EqualValues(t, 1, d.Packing.Packed)
	idx, _ := l.Snapshot()
	require.Equal(t, "Game.nkit.iso", idx.Catalog.Games[0].Files[0].Name)
	require.NoError(t, l.Manage(t.Context(), dir, ManagementRequest{Action: "restore", System: "gamecube", Revision: d.PackingRevision}))
	d = settle(t, &l)
	require.Empty(t, d.Packing.Failure)
	restored, err := os.ReadFile(filepath.Join(root, "GameCube/Game.nkit.iso"))
	require.NoError(t, err)
	require.Equal(t, data, string(restored))
}
