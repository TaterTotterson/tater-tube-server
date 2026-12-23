package gamelibrary

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

const MaxSwitchKeysBytes = 1 << 20

var ErrSwitchKeysBusy = errors.New("wait for the current packing job before replacing prod.keys")

func switchKeysPath(dir string) string {
	return filepath.Join(dir, "taterpak", ".switch", "prod.keys")
}

func resolveSwitchKeys(dir string) (string, error) {
	if dir != "" {
		name := switchKeysPath(dir)
		if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
			name, err := filepath.Abs(name)
			if err != nil {
				return "", taterpak.ErrSwitchKeys
			}
			return taterpak.ResolveSwitchKeys(name)
		}
	}
	return taterpak.ResolveSwitchKeys("")
}

func SwitchKeysReady(dir string) bool {
	_, err := resolveSwitchKeys(dir)
	return err == nil
}

func (l *Library) SaveSwitchKeys(dir string, data []byte) error {
	if dir == "" || len(data) > MaxSwitchKeysBytes || !looksLikeSwitchKeys(data) {
		return fs.ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// Packing may open the file at several points in one job.
	if l.packing.Running && (l.packing.Operation == "auto" || l.packing.Operation == "manage") {
		return ErrSwitchKeysBusy
	}
	return write(switchKeysPath(dir), data)
}

func looksLikeSwitchKeys(data []byte) bool {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		name, value, ok := bytes.Cut(bytes.TrimSpace(line), []byte("="))
		if ok && len(bytes.TrimSpace(name)) > 0 && name[0] != '#' && len(bytes.TrimSpace(value)) > 0 {
			return true
		}
	}
	return false
}
