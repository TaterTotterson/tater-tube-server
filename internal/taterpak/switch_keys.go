package taterpak

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var ErrSwitchKeys = errors.New("Switch packing requires a readable prod.keys file. Upload it under TaterPak → Switch or set TATERPAK_SWITCH_KEYS to its absolute path")

func IsSwitchPackage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".nsp", ".xci", ".nsz", ".xcz":
		return true
	default:
		return false
	}
}

// Resolve only the server configuration and file access. The packing worker
// determines whether the configured file works for the selected game.
func ResolveSwitchKeys(name string) (string, error) {
	if name == "" {
		name = os.Getenv("TATERPAK_SWITCH_KEYS")
	}
	if !filepath.IsAbs(name) {
		return "", ErrSwitchKeys
	}
	info, err := os.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", ErrSwitchKeys
	}
	file, err := os.Open(name)
	if err != nil {
		return "", ErrSwitchKeys
	}
	defer file.Close()
	var first [1]byte
	if n, _ := file.Read(first[:]); n != len(first) {
		return "", ErrSwitchKeys
	}
	return name, nil
}
