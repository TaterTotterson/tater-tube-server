package gameshare

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSettings(t *testing.T) {
	cfg := ROMShareDefaults()
	require.False(t, cfg.Enabled)
	require.NoError(t, cfg.Validate())
	for _, name := range []string{"", "abc\npath=/", "[other]", "guest +", "a/b", strings.Repeat("a", 32)} {
		require.Error(t, Options{Share: name, User: "player"}.Validate())
		require.Error(t, Options{Share: "TaterROMs", User: name}.Validate())
	}
	for _, name := range []string{"Global", "homes", "PRINTERS"} {
		require.Error(t, Options{Share: name, User: "player"}.Validate())
	}
}

func TestMiSTerDefaultsAndIniPassword(t *testing.T) {
	m := MiSTerDefaults()
	require.NoError(t, m.Validate())
	require.False(t, m.Enabled)
	require.NotEqual(t, ROMShareDefaults().User, m.User)
	require.NotEqual(t, ROMShareDefaults().Share, m.Share)
	require.True(t, ValidMiSTerPassword("Valid!.@_+=%-24"))
	for _, p := range []string{"", "short", "invalid,opts", "quote\"invalid", "line\nbreak", "unsafe$value", strings.Repeat("x", 129)} {
		require.False(t, ValidMiSTerPassword(p))
	}
}
