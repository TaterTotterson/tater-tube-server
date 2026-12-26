package gamelibrary

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
	"github.com/gofrs/flock"
	"github.com/google/uuid"
)

const backupDir = ".TaterPak-Backups"

var errUnchanged = errors.New("game is already packed or cannot be packed in place")
var errChanged = errors.New("game changed since it was scanned")

// A transaction only publishes to unoccupied paths. Hold displaced files
// in the hidden folder until every member and the management record are safe.
// A conflicting new file is never replaced, including during rollback.
type change struct {
	root    *os.Root
	work    string
	scratch string
	journal string
	lock    *flock.Flock
	undo    []func() error
	held    []string
	commit  bool
}

func beginChange(dir, library, scratch string) (*change, error) {
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, err
	}
	folder := stagingDirectory(dir)
	if err = os.MkdirAll(folder, 0700); err != nil {
		root.Close()
		return nil, err
	}
	lock, err := lockStaging(folder)
	if err != nil {
		root.Close()
		return nil, err
	}
	id := uuid.NewString()
	stage := packingStaging{Library: library, Scratch: scratch}
	tx := &change{
		root: root, work: stagingWork(id), scratch: stage.scratchPath(id),
		journal: filepath.Join(folder, id+".json"), lock: lock,
	}
	// Persist the owned paths before placing anything in them.
	if err = store(tx.journal, stage); err != nil {
		lock.Close()
		root.Close()
		return nil, err
	}
	if err = root.MkdirAll(backupDir, 0700); err == nil {
		info, statErr := root.Lstat(backupDir)
		if statErr != nil || !info.IsDir() {
			err = errors.New("the TaterPak backup folder must be a real directory")
		} else {
			err = root.Mkdir(tx.work, 0700)
		}
	}
	if err == nil && tx.scratch != "" {
		err = os.MkdirAll(tx.scratch, 0700)
	}
	if err != nil {
		tx.finish(&err)
		return nil, err
	}
	return tx, nil
}
func (tx *change) finish(result *error) {
	if !tx.commit {
		for i := len(tx.undo) - 1; i >= 0; i-- {
			if err := tx.undo[i](); err != nil {
				*result = errors.Join(*result, err)
			}
		}
	} else {
		for _, file := range tx.held {
			_ = tx.root.Remove(file)
		}
	}
	cleanupErr := tx.root.RemoveAll(tx.work)
	if tx.scratch != "" {
		cleanupErr = errors.Join(cleanupErr, os.RemoveAll(tx.scratch))
	}
	if cleanupErr == nil {
		cleanupErr = os.Remove(tx.journal)
	}
	if cleanupErr != nil && !tx.commit {
		*result = errors.Join(*result, cleanupErr)
	}
	tx.root.Close()
	tx.lock.Close()
}

func (tx *change) publish(ctx context.Context, from, to string) (fs.FileInfo, error) {
	fi, err := taterpak.Publish(ctx, tx.root, from, to)
	if err != nil {
		return nil, err
	}
	tx.undo = append(tx.undo, func() error {
		if other, e := tx.root.Lstat(to); e == nil && os.SameFile(fi, other) && version(fi) == version(other) {
			return tx.root.Remove(to)
		}
		return nil
	})
	return fi, nil
}

func (tx *change) take(rel string, expect fs.FileInfo) error {
	// SMB file IDs can be derived from the path. Keep a handle across the
	// move so we can check identity both before and after the name changes.
	pin, err := tx.root.Open(rel)
	if err != nil {
		return err
	}
	defer pin.Close()
	before, err := pin.Stat()
	if err != nil || !os.SameFile(before, expect) || version(before) != version(expect) {
		return errChanged
	}
	hold := backupDir + "/.hold-" + uuid.NewString()
	if err := tx.root.Rename(rel, hold); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error {
		// Rollback must run even if cancellation triggered it. If the
		// destination is now occupied, preserve the held file for recovery.
		if _, e := taterpak.Publish(context.Background(), tx.root, hold, rel); e != nil {
			return fmt.Errorf("could not restore %s, retained at %s: %w", rel, hold, e)
		}
		return tx.root.Remove(hold)
	})
	after, err := pin.Stat()
	if err != nil {
		return err
	}
	fi, err := tx.root.Lstat(hold)
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(fi, after) || version(fi) != version(expect) {
		return errChanged
	}
	tx.held = append(tx.held, hold)
	return nil
}

func (tx *change) fingerprint(ctx context.Context, rel string, size int64) (fs.FileInfo, string, error) {
	fi, err := tx.root.Lstat(rel)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != size {
		return nil, "", errChanged
	}
	f, err := tx.root.Open(rel)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if err = ctx.Err(); err != nil {
			return nil, "", err
		}
		n, readErr := f.Read(buf)
		h.Write(buf[:n])
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, "", readErr
		}
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(fi, after) || version(fi) != version(after) {
		return nil, "", errChanged
	}
	return after, fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (tx *change) check(ctx context.Context, rel string, m taterpak.Member) (fs.FileInfo, error) {
	fi, digest, err := tx.fingerprint(ctx, rel, m.Size)
	if err != nil {
		return nil, err
	}
	if digest != m.SHA256 {
		return nil, errChanged
	}
	return fi, nil
}

func expandedRel(system, rel string) string {
	switch {
	case system == "switch" && ext(rel) == "nsz":
		return strings.TrimSuffix(rel, path.Ext(rel)) + ".nsp"
	case system == "switch" && ext(rel) == "xcz":
		return strings.TrimSuffix(rel, path.Ext(rel)) + ".xci"
	case system == "xbox" && ext(rel) == "cci":
		stem, _ := xboxdisc.CCIName(rel)
		return stem + ".iso"
	case system == "xbox" && ext(rel) == "cso":
		return strings.TrimSuffix(rel, path.Ext(rel)) + ".iso"
	case ext(rel) == "chd":
		if output := chdOutput(system); output != "" {
			return strings.TrimSuffix(rel, path.Ext(rel)) + "." + output
		}
	}
	return rel
}

func chdOutput(system string) string {
	s := lookup(system)
	if s == nil || !slices.Contains(s.extensions, "chd") {
		return ""
	}
	if slices.Contains(s.extensions, "cue") {
		return "cue"
	}
	if slices.Contains(s.extensions, "iso") {
		return "iso"
	}
	return ""
}

func outputMembers(system string, files []string) []string {
	if len(files) != 1 && !(system == "xbox" && ext(files[0]) == "cci") {
		return files
	}
	rel := expandedRel(system, files[0])
	if ext(files[0]) == "chd" && ext(rel) == "cue" {
		return []string{rel, strings.TrimSuffix(rel, path.Ext(rel)) + ".bin"}
	}
	return []string{rel}
}

func sourceMembers(rec managedGame) []taterpak.Member {
	if len(rec.Sources) > 0 {
		return rec.Sources
	}
	return rec.Members
}

func (idx *Index) convert(ctx context.Context, dir string, g Game, prior managedGame, save func(managedGame) error, report taterpak.PackReporter) (result error) {
	report.Phase("preparing")
	files := idx.manageable(g)
	if len(files) == 0 {
		return errUnchanged
	}
	if prior.ID != "" && !prior.Restored && !prior.unavailable {
		return errors.New("there is an existing management record for this game")
	}
	if g.System == "xbox360" {
		if len(g.Files) == 1 && ext(g.Files[0].Name) == "iso" {
			return idx.packXbox360ISO(ctx, dir, g, prior, save, report)
		}
		return idx.packGoD(ctx, dir, g, prior, files, save, report)
	}
	cfg := idx.Settings
	if slices.ContainsFunc(files, taterpak.IsSwitchPackage) {
		keys, err := resolveSwitchKeys(dir)
		if err != nil {
			return err
		}
		cfg.TaterPak.SwitchKeysPath = keys
	}
	scratch := cfg.TaterPak.Directory
	if scratch == "" {
		scratch = os.TempDir()
	}
	tx, err := beginChange(dir, cfg.Root, scratch)
	if err != nil {
		return err
	}
	defer tx.finish(&result)
	outputs := outputMembers(g.System, files)
	target := targetName(outputs[0])
	if _, err = tx.root.Lstat(target); err == nil {
		return errUnchanged
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for i, rel := range files {
		st, err := tx.root.Lstat(rel)
		if err != nil || !st.Mode().IsRegular() || version(st) != g.Files[i].Version {
			return errChanged
		}
	}
	converted := outputs[0] != files[0]
	chd := converted && ext(files[0]) == "chd"
	var sources []taterpak.Member
	if converted {
		directory, err := tx.root.Open(path.Dir(files[0]))
		if err != nil {
			return err
		}
		defer directory.Close()
		entries, err := directory.ReadDir(-1)
		if err != nil {
			return err
		}
		for _, output := range outputs {
			for _, entry := range entries {
				if strings.EqualFold(entry.Name(), path.Base(output)) {
					return errUnchanged
				}
			}
		}
		for i, rel := range files {
			fi, digest, err := tx.fingerprint(ctx, rel, g.Files[i].Size)
			if err != nil || version(fi) != g.Files[i].Version {
				return errChanged
			}
			sources = append(sources, taterpak.Member{Name: path.Base(rel), Size: fi.Size(), SHA256: digest})
		}
	}
	cfg.TaterPak.Directory = tx.scratch
	stage, err := tx.root.OpenRoot(tx.work)
	if err != nil {
		return err
	}
	var original, stored int64
	if chd {
		original, stored, err = taterpak.PackCHD(ctx, cfg.Root, files[0], ext(outputs[0]), stage, cfg.TaterPak, packMetadata(g), report)
	} else {
		original, stored, err = taterpak.PackWithProgress(ctx, cfg.Root, files, stage, cfg.TaterPak, packMetadata(g), report)
	}
	stage.Close()
	if err != nil {
		return err
	}
	if _, err = tx.publish(ctx, path.Join(tx.work, target), target); err != nil {
		return err
	}
	archive, err := taterpak.Inspect(ctx, cfg.Root, target)
	if err != nil {
		return err
	}
	sourceBytes := original
	if chd {
		sourceBytes = archive.Bytes
	}
	if archive.Metadata.SourceBytes != sourceBytes || len(archive.Members) != len(outputs) || archive.Source.Size() != stored ||
		(!converted && archive.Bytes != original) {
		return errChanged
	}
	for _, output := range outputs {
		if _, ok := archive.Member(path.Base(output)); !ok {
			if g.System == "xbox" && converted && archive.Members[0].Name == path.Base(files[0]) {
				return errUnchanged // The CSO is not a supported Stellar Xbox image.
			}
			return errChanged
		}
	}
	if converted && !chd {
		m := archive.Members[0]
		if strings.ToLower(m.OriginalExtension) != "."+ext(files[0]) {
			return errChanged
		}
	}
	report.Phase("verifying")
	if err = archive.Verify(ctx); err != nil {
		return err
	}
	report.Phase("saving")
	backupStamps := map[string]string{}
	for i, rel := range files {
		var expected taterpak.Member
		if converted {
			expected = sources[i]
		} else {
			expected, _ = archive.Member(path.Base(rel))
		}
		fi, err := tx.check(ctx, rel, expected)
		if err != nil {
			return err
		}
		if version(fi) != g.Files[i].Version {
			return errChanged
		}
		if !cfg.TaterPak.DeleteOriginals {
			dest := path.Join(backupDir, rel)
			if err = tx.root.MkdirAll(path.Dir(dest), 0700); err != nil {
				return err
			}
			backup, err := tx.publish(ctx, rel, dest)
			if err != nil {
				return err
			}
			backupStamps[expected.Name] = version(backup) + ";"
		}
		if err = tx.take(rel, fi); err != nil {
			return err
		}
	}
	current, err := tx.root.Lstat(target)
	if err != nil || !os.SameFile(current, archive.Source) || version(current) != version(archive.Source) {
		return errChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	outputID := g.ID
	if converted {
		outputID = hash(cfg.Root + "\x00" + g.System + "\x00" + outputs[0])
	}
	rec := managedGame{ID: outputID, System: g.System, Title: g.Title, Archive: target, Members: archive.Members, Sources: sources,
		Original: original, Stored: stored, Backup: !cfg.TaterPak.DeleteOriginals,
		LifetimeSaved: prior.LifetimeSaved + original - stored, Restores: prior.Restores}
	for _, m := range sourceMembers(rec) {
		rec.BackupVersion += backupStamps[m.Name]
	}
	if err = save(rec); err != nil {
		return err
	}
	tx.commit = true
	if idx.managed != nil && !converted {
		for _, f := range g.Files {
			idx.managed.moves.Store(f.ID, downloadSource{archive: archive})
		}
	}
	return nil
}

func (idx *Index) recoverGame(ctx context.Context, dir string, rec managedGame, restore bool, save func(managedGame) error) (result error) {
	if len(rec.GoDArchives) > 0 {
		return idx.recoverGoD(ctx, dir, rec, restore, save)
	}
	if !safe(rec.Archive) || ext(rec.Archive) != "tpak" || strings.HasPrefix(rec.Archive, ".") {
		return fs.ErrInvalid
	}
	tx, err := beginChange(dir, idx.Settings.Root, "")
	if err != nil {
		return err
	}
	defer tx.finish(&result)
	a, err := taterpak.Inspect(ctx, idx.Settings.Root, rec.Archive)
	if err != nil {
		return err
	}
	if !slices.Equal(a.Members, rec.Members) || a.Source.Size() != rec.Stored || a.Metadata.SourceBytes != rec.archiveSourceBytes() {
		return errChanged
	}
	if !rec.Backup {
		if !restore {
			return fs.ErrInvalid
		}
		if err = a.RestoreTo(ctx, filepath.Join(idx.Settings.Root, tx.work)); err != nil {
			return err
		}
	} else if !restore {
		// Only purge backups when the remaining archive verifies in full.
		if err = a.Verify(ctx); err != nil {
			return err
		}
	}
	restored := map[string]fs.FileInfo{}
	members := a.Members
	if rec.Backup {
		members = sourceMembers(rec)
	}
	for _, m := range members {
		if !safe(m.Name) || path.Base(m.Name) != m.Name || len(m.SHA256) != 64 {
			return fs.ErrInvalid
		}
		rel := path.Join(path.Dir(rec.Archive), m.Name)
		src := path.Join(backupDir, rel)
		if !rec.Backup {
			src = path.Join(tx.work, m.Name)
		}
		fi, err := tx.check(ctx, src, m)
		if err != nil {
			return err
		}
		if restore {
			published, err := tx.publish(ctx, src, rel)
			if err != nil {
				return err
			}
			restored[hash(idx.Settings.Root+"\x00"+rel)] = published
		}
		if rec.Backup {
			if err = tx.take(src, fi); err != nil {
				return err
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	current, err := tx.root.Lstat(rec.Archive)
	if err != nil || !os.SameFile(a.Source, current) || version(a.Source) != version(current) {
		return errChanged
	}
	if restore {
		if err = tx.take(rec.Archive, a.Source); err != nil {
			return err
		}
		rec.Restored = true
		rec.Restores++
	}
	rec.Backup = false
	rec.BackupVersion = ""
	if err = save(rec); err != nil {
		return err
	}
	tx.commit = true
	if idx.managed != nil {
		for id, fi := range restored {
			idx.managed.moves.Store(id, downloadSource{raw: fi})
		}
	}
	return nil
}
