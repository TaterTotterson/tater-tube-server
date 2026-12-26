package gamelibrary

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

// Each GoD member gets its own TPAK in the original directory. The package
// remains one managed game, so packing, restoring and discarding backups
// all work on the complete set.
func (idx *Index) goDPackFiles(g Game) []string {
	files := idx.Xbox360GoD(g.ID)
	if files == nil || g.XboxTitleID == 0 {
		return nil
	}
	paths := make([]string, 0, len(files))
	for _, file := range files {
		if idx.IsPacked(file.ID) {
			return nil
		}
		paths = append(paths, idx.files[file.ID].rel)
	}
	return paths
}

func (idx *Index) packedGoD(g Game) bool {
	files := idx.Xbox360GoD(g.ID)
	if files == nil {
		return false
	}
	for _, file := range files {
		rel := idx.files[file.ID].rel
		if a := idx.packed[rel]; a != nil {
			if len(a.Members) != 1 || a.Members[0].Name != path.Base(rel) {
				return false
			}
		} else if idx.cachedPaks[rel].Rel == "" {
			return false
		}
	}
	return true
}

func (r managedGame) memberPath(name string) string {
	dir := path.Dir(r.Archive)
	if len(r.GoDArchives) > 0 && name != r.Members[0].Name {
		dir = path.Join(dir, r.Members[0].Name+".data")
	}
	return path.Join(dir, name)
}

func (idx *Index) discoverGoD(g Game, previous managedGame) managedGame {
	r := managedGame{
		ID: g.ID, System: g.System, Title: g.Title,
		Restores: previous.Restores, LifetimeSaved: previous.LifetimeSaved,
	}
	for _, file := range g.Files {
		a := idx.packed[idx.files[file.ID].rel]
		if r.Archive == "" {
			r.Archive = a.Rel
		}
		r.Members = append(r.Members, a.Members[0])
		r.GoDArchives = append(r.GoDArchives, a.Rel)
		r.Original += a.Bytes
		r.Stored += a.Source.Size()
	}
	if !previous.Restored && slices.Equal(previous.GoDArchives, r.GoDArchives) &&
		previous.Stored == r.Stored && slices.Equal(previous.Members, r.Members) {
		r.derived, r.Backup, r.BackupVersion = previous.derived, previous.Backup, previous.BackupVersion
		r.SourceISO, r.SourceISOVersion, r.Sources = previous.SourceISO, previous.SourceISOVersion, previous.Sources
	} else {
		r.derived = true
		r.LifetimeSaved += r.Original - r.Stored
	}
	return r
}

func (idx *Index) packGoD(ctx context.Context, dir string, g Game, prior managedGame, files []string,
	save func(managedGame) error, report taterpak.PackReporter) (result error) {
	cfg := idx.Settings
	scratch := cfg.TaterPak.Directory
	if scratch == "" {
		scratch = os.TempDir()
	}
	tx, err := beginChange(dir, cfg.Root, scratch)
	if err != nil {
		return err
	}
	defer tx.finish(&result)
	cfg.TaterPak.Directory = tx.scratch
	stage, err := tx.root.OpenRoot(tx.work)
	if err != nil {
		return err
	}
	defer stage.Close()

	for i, file := range files {
		if _, err := tx.root.Lstat(targetName(file)); err == nil {
			return errUnchanged
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		fi, err := tx.root.Lstat(file)
		if err != nil || !fi.Mode().IsRegular() || version(fi) != g.Files[i].Version {
			return errChanged
		}
	}
	rec := managedGame{ID: g.ID, System: g.System, Title: g.Title, Archive: targetName(files[0]),
		Backup: !cfg.TaterPak.DeleteOriginals, LifetimeSaved: prior.LifetimeSaved, Restores: prior.Restores}
	for i, file := range files {
		memberReport := func(p taterpak.PackProgress) {
			p.Member, p.Members = i+1, len(files)
			if report != nil {
				report(p)
			}
		}
		original, stored, err := taterpak.PackWithProgress(ctx, cfg.Root, []string{file}, stage, cfg.TaterPak,
			packMetadata(g), memberReport)
		if err != nil {
			return err
		}
		a, err := taterpak.Inspect(ctx, cfg.Root, path.Join(tx.work, targetName(file)))
		if err != nil {
			return err
		}
		if a.Source.Size() != stored || a.Bytes != original || a.Metadata.SourceBytes != original ||
			len(a.Members) != 1 || a.Members[0].Name != path.Base(file) || original != g.Files[i].Size {
			return errChanged
		}
		memberReport(taterpak.PackProgress{Phase: "verifying"})
		if err := a.Verify(ctx); err != nil {
			return err
		}
		rec.Members = append(rec.Members, a.Members[0])
		rec.GoDArchives = append(rec.GoDArchives, targetName(file))
		rec.Original += original
		rec.Stored += stored
	}

	report.Phase("saving")
	published := make([]*taterpak.Archive, len(files))
	for i, file := range files {
		target := targetName(file)
		if _, err := tx.publish(ctx, path.Join(tx.work, target), target); err != nil {
			return err
		}
		a, err := taterpak.Inspect(ctx, cfg.Root, target)
		if err != nil {
			return err
		}
		if !slices.Equal(a.Members, rec.Members[i:i+1]) {
			return errChanged
		}
		published[i] = a
	}
	for i, file := range files {
		fi, err := tx.check(ctx, file, rec.Members[i])
		if err != nil {
			return err
		}
		if version(fi) != g.Files[i].Version {
			return errChanged
		}
		if rec.Backup {
			dest := path.Join(backupDir, file)
			if err = tx.root.MkdirAll(path.Dir(dest), 0700); err != nil {
				return err
			}
			backup, err := tx.publish(ctx, file, dest)
			if err != nil {
				return err
			}
			rec.BackupVersion += version(backup) + ";"
		}
		// Keep the old catalog's file IDs usable while the rest of the set is moving.
		idx.redirectGoDMember(tx, g.Files[i].ID, downloadSource{archive: published[i]})
		if err := tx.take(file, fi); err != nil {
			return err
		}
	}
	for _, a := range published {
		if !sameGoDArchive(tx, a) {
			return errChanged
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	rec.LifetimeSaved += rec.Original - rec.Stored
	if err := save(rec); err != nil {
		return err
	}
	tx.commit = true
	return nil
}

func (idx *Index) redirectGoDMember(tx *change, id string, source downloadSource) {
	fallback, existed := idx.managed.moves.Swap(id, source)
	tx.undo = append(tx.undo, func() error {
		if existed {
			idx.managed.moves.Store(id, fallback)
		} else {
			idx.managed.moves.Delete(id)
		}
		return nil
	})
}

func sameGoDArchive(tx *change, a *taterpak.Archive) bool {
	current, err := tx.root.Lstat(a.Rel)
	return err == nil && os.SameFile(a.Source, current) && version(a.Source) == version(current)
}

func (idx *Index) recoverGoD(ctx context.Context, dir string, rec managedGame, restore bool,
	save func(managedGame) error) (result error) {
	if rec.System != "xbox360" || !safe(rec.Archive) || strings.HasPrefix(rec.Archive, ".") ||
		ext(rec.Archive) != "tpak" || len(rec.Members) < 2 || len(rec.Members) > 512 ||
		len(rec.GoDArchives) != len(rec.Members) || rec.GoDArchives[0] != rec.Archive ||
		!xboxPackagePath(rec.memberPath(rec.Members[0].Name)) ||
		!strings.EqualFold(path.Base(path.Dir(rec.Archive)), "00007000") ||
		path.Base(rec.Members[0].Name) != rec.Members[0].Name {
		return fs.ErrInvalid
	}
	if !restore && !rec.Backup {
		return fs.ErrInvalid
	}
	tx, err := beginChange(dir, idx.Settings.Root, "")
	if err != nil {
		return err
	}
	defer tx.finish(&result)
	archives := make([]*taterpak.Archive, len(rec.Members))
	var original, stored int64
	for i, member := range rec.Members {
		if i > 0 && member.Name != fmt.Sprintf("Data%04d", i-1) {
			return fs.ErrInvalid
		}
		archive := rec.GoDArchives[i]
		if !safe(archive) || ext(archive) != "tpak" || path.Dir(archive) != path.Dir(rec.memberPath(member.Name)) {
			return fs.ErrInvalid
		}
		a, err := taterpak.Inspect(ctx, idx.Settings.Root, archive)
		if err != nil {
			return err
		}
		if !slices.Equal(a.Members, rec.Members[i:i+1]) || a.Metadata.SourceBytes != member.Size {
			return errChanged
		}
		archives[i] = a
		original += a.Bytes
		stored += a.Source.Size()
	}
	if original != rec.Original || stored != rec.Stored {
		return errChanged
	}
	for i, m := range rec.Members {
		a, rel := archives[i], rec.memberPath(m.Name)
		src := path.Join(backupDir, rel)
		if !rec.Backup {
			if err := a.RestoreTo(ctx, filepath.Join(idx.Settings.Root, tx.work)); err != nil {
				return err
			}
			src = path.Join(tx.work, m.Name)
		} else if !restore {
			if err := a.Verify(ctx); err != nil {
				return err
			}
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
			idx.redirectGoDMember(tx, hash(idx.Settings.Root+"\x00"+rel), downloadSource{raw: published})
		}
		if rec.Backup {
			if err := tx.take(src, fi); err != nil {
				return err
			}
		}
		if !sameGoDArchive(tx, a) {
			return errChanged
		}
		if restore {
			if err := tx.take(a.Rel, a.Source); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if restore {
		rec.Restored = true
		rec.Restores++
	}
	rec.Backup, rec.BackupVersion = false, ""
	if err := save(rec); err != nil {
		return err
	}
	tx.commit = true
	return nil
}
