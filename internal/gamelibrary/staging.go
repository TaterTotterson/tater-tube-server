package gamelibrary

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	"github.com/google/uuid"
)

type packingStaging struct {
	Library string
	Scratch string `json:",omitempty"`
}

func stagingDirectory(dir string) string { return filepath.Join(dir, "taterpak", "staging") }

func lockStaging(dir string) (*flock.Flock, error) {
	lock := flock.New(filepath.Join(dir, "lock"), flock.SetPermissions(0600))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, errors.New("TaterPak staging is already in use")
	}
	return lock, nil
}

func stagingWork(id string) string { return path.Join(backupDir, ".work-"+id) }

func (s packingStaging) scratchPath(id string) string {
	if s.Scratch == "" {
		return ""
	}
	return filepath.Join(s.Scratch, ".taterpack-"+id)
}

func (s packingStaging) remove(id string) error {
	// A .hold file may be the sole remaining copy of an original. These
	// records identify only the separate directories with derived output.
	var scratchErr error
	if scratch := s.scratchPath(id); scratch != "" {
		scratchErr = os.RemoveAll(scratch)
	}
	root, err := os.OpenRoot(s.Library)
	if err != nil {
		return errors.Join(scratchErr, err)
	}
	defer root.Close()
	info, err := root.Lstat(backupDir)
	if errors.Is(err, fs.ErrNotExist) {
		return scratchErr
	}
	if err != nil {
		return errors.Join(scratchErr, err)
	}
	if !info.IsDir() {
		return errors.Join(scratchErr, fs.ErrInvalid)
	}
	return errors.Join(scratchErr, root.RemoveAll(stagingWork(id)))
}

// CleanPackingStaging reclaims paths recorded before a pack or restore
// started. The lock excludes a job still running in another instance.
func CleanPackingStaging(dir string) error {
	folder := stagingDirectory(dir)
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	lock, err := lockStaging(folder)
	if err != nil {
		return err
	}
	defer lock.Close()
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	var result error
	for _, entry := range entries {
		id, jsonFile := strings.CutSuffix(entry.Name(), ".json")
		parsed, err := uuid.Parse(id)
		if !jsonFile || err != nil || parsed.String() != id || !entry.Type().IsRegular() {
			continue
		}
		journal := filepath.Join(folder, entry.Name())
		var stage packingStaging
		data, err := os.ReadFile(journal)
		if err == nil {
			err = json.Unmarshal(data, &stage)
		}
		if err == nil && (!filepath.IsAbs(stage.Library) || stage.Scratch != "" && !filepath.IsAbs(stage.Scratch)) {
			err = fs.ErrInvalid
		}
		if err == nil {
			err = stage.remove(id)
		}
		if err == nil {
			err = os.Remove(journal)
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("TaterPak staging %s: %w", id, err))
		}
	}
	return result
}
