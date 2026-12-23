//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/stretchr/testify/require"
)

func TestConnectXNamesDoNotOverrideOtherConsoles(t *testing.T) {
	s := supervisor{}
	s.xbox = device{unixUser: "abc", cfg: settings{Options: netiso.Defaults()}}
	s.xbox.cfg.Enabled = true
	s.mister = device{unixUser: "tatermister", cfg: settings{Options: netiso.MiSTerDefaults()}}
	s.connectX = device{unixUser: "tater360", cfg: settings{Options: netiso.ConnectXDefaults()}}
	opts := netiso.ConnectXDefaults()
	require.NoError(t, s.checkNames(&s.connectX, opts))
	for _, name := range []string{"XBOX", "ABC", "TaterMister"} {
		conflict := opts
		conflict.User = name
		require.Error(t, s.checkNames(&s.connectX, conflict), name)
	}
	opts.Share = "taterxbox"
	require.Error(t, s.checkNames(&s.connectX, opts))
}

func TestDirectSharesRequireSeparateBackups(t *testing.T) {
	t.Setenv("TATERMOUNT", "0")
	root := t.TempDir()
	games := filepath.Join(root, "games")
	mister := device{root: root, folder: games}
	connectX := device{root: games, folder: games}
	require.Error(t, connectX.checkFolder())
	require.NoError(t, os.Mkdir(games, 0700))
	require.NoError(t, mister.checkFolder())
	require.NoError(t, connectX.checkFolder())
	require.NoError(t, os.Mkdir(filepath.Join(games, ".TaterPak-Backups"), 0700))
	require.Error(t, mister.checkFolder())
	require.Error(t, connectX.checkFolder())
}

func TestConnectXRequiresValidAddressOnRestart(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	require.NoError(t, err)
	defer root.Close()
	s := supervisor{root: root}
	d := device{filename: "xbox360.json", route: netiso.ConnectXPath, unixUser: "tater360"}
	saved := settings{Options: netiso.ConnectXDefaults(), Account: []byte("tater360:fixture\n")}
	saved.Enabled = true
	require.NoError(t, s.save(d.filename, saved))
	d.load(root)
	require.NotEmpty(t, d.problem)
	require.False(t, d.cfg.Enabled)

	saved.ClientIP = "192.168.1.34"
	require.NoError(t, s.save(d.filename, saved))
	restarted := device{filename: d.filename, route: d.route, unixUser: d.unixUser}
	restarted.load(root)
	require.Empty(t, restarted.problem)
	require.Equal(t, saved, restarted.cfg)
}
