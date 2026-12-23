package netiso

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSettings(t *testing.T) {
	cfg := Defaults()
	require.False(t, cfg.Enabled)
	require.NoError(t, cfg.Validate())
	for _, name := range []string{"", "abc\npath=/", "[other]", "guest +", "a/b", strings.Repeat("a", 32)} {
		require.Error(t, Options{Share: name, User: "player"}.Validate())
		require.Error(t, Options{Share: "TaterXbox", User: name}.Validate())
	}
	for _, name := range []string{"Global", "homes", "PRINTERS"} {
		require.Error(t, Options{Share: name, User: "player"}.Validate())
	}
}

func TestConnectXOnlyAcceptsOnePrivateConsole(t *testing.T) {
	cfg := ConnectXDefaults()
	require.False(t, cfg.Enabled)
	require.NoError(t, cfg.ValidateFor(ConnectXPath))
	cfg.Enabled = true
	for _, ip := range []string{"", "127.0.0.1", "0.0.0.0", "192.168.1.0/24", "192.168.1.*", "172.32.1.1", "2001:db8::1", "::ffff:10.2.3.4", "10.2.3.4\n[global]"} {
		cfg.ClientIP = ip
		require.Error(t, cfg.ValidateFor(ConnectXPath), ip)
	}
	for _, ip := range []string{"10.0.1.2", "192.168.2.50", "172.16.20.1", "172.31.30.9"} {
		cfg.ClientIP = ip
		require.NoError(t, cfg.ValidateFor(ConnectXPath))
		require.Error(t, cfg.ValidateFor(MiSTerPath))
		require.Error(t, cfg.ValidateFor(""))
	}
	t.Setenv("TATERMOUNT", "1")
	require.Equal(t, ConnectXGames, ShareRoot(ConnectXGames))
	require.Equal(t, "/run/tatermount/xbox", ShareRoot(Root))
	require.Equal(t, "/run/tatermount/mister", ShareRoot(MiSTerRoot))
}

func TestListOnlyRelativeDiscs(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"Demo/Zed.xiso.ISO", "Demo/Alpha.csO", "Bravo.XISO", "other.xbe", ".trash/game.iso", "Tater Tube/demo.iso", "illegal;.iso"} {
		path := filepath.Join(root, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte("test"), 0600))
	}
	require.NoError(t, os.Symlink(filepath.Join(root, "Demo"), filepath.Join(root, "link")))
	require.NoError(t, os.Symlink(filepath.Join(root, "Bravo.XISO"), filepath.Join(root, "link.iso")))
	data, err := List(root)
	require.NoError(t, err)
	require.Equal(t, []Game{{"Alpha", "Demo/Alpha.csO"}, {"Bravo", "Bravo.XISO"}, {"Zed", "Demo/Zed.xiso.ISO"}}, data.Games)
	require.Equal(t, 1, data.Skipped)
	_, err = List(filepath.Join(root, "link"))
	require.Error(t, err)
	for _, path := range []string{"a//b.cso", "a/../Game.iso", "a\\b.cso", "/Game.iso", ".hidden/Secret.iso", "a /disc.iso", "a.\n.iso", strings.Repeat("x", 236) + ".iso"} {
		require.False(t, validPath(path), path)
	}
}

func TestMiSTerDefaultsAndIniPassword(t *testing.T) {
	m := MiSTerDefaults()
	require.NoError(t, m.Validate())
	require.False(t, m.Enabled)
	require.NotEqual(t, Defaults().User, m.User)
	require.NotEqual(t, Defaults().Share, m.Share)
	require.True(t, ValidMiSTerPassword("Valid!.@_+=%-24"))
	for _, p := range []string{"", "short", "invalid,opts", "quote\"invalid", "line\nbreak", "unsafe$value", strings.Repeat("x", 129)} {
		require.False(t, ValidMiSTerPassword(p))
	}
}
