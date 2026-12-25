//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/gameshare"
	"github.com/stretchr/testify/require"
)

func TestSharedSambaRequiresSMB2(t *testing.T) {
	conf := globalConfig("/tmp/fixture-accounts")
	require.Contains(t, conf, "server min protocol = SMB2_02")
	require.NotContains(t, conf, "config file =")
}

func TestShareNamesDoNotOverrideOtherShares(t *testing.T) {
	s := supervisor{
		mister: device{unixUser: "tatermister", cfg: settings{Options: gameshare.MiSTerDefaults()}},
		roms:   device{unixUser: "taterroms", cfg: settings{Options: gameshare.ROMShareDefaults()}},
	}
	s.mister.cfg.Enabled = true
	opts := gameshare.ROMShareDefaults()
	require.NoError(t, s.checkNames(&s.roms, opts))
	opts.Share = "tatermister"
	require.Error(t, s.checkNames(&s.roms, opts))
}

func TestDirectSharesRequireSeparateBackups(t *testing.T) {
	t.Setenv("TATERMOUNT", "0")
	root := t.TempDir()
	games := filepath.Join(root, "games")
	mister := device{root: root, folder: games}
	require.NoError(t, os.Mkdir(games, 0700))
	require.NoError(t, mister.checkFolder())
	require.NoError(t, os.Mkdir(filepath.Join(games, ".TaterPak-Backups"), 0700))
	require.Error(t, mister.checkFolder())
}
