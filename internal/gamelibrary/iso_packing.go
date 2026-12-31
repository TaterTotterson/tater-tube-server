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
)

type contextInput struct {
	ctx context.Context
	in  io.Reader
}

func rootEntries(root *os.Root, rel string) ([]fs.DirEntry, error) {
	file, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.ReadDir(-1)
}

func (r contextInput) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(p)
}

// Check the converter's entire private output before publishing any archive.
// A disc produces one 00007000 header and its consecutive DataNNNN parts.
func convertedGoD(folder string) (string, []string, xboxPackage, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return "", nil, xboxPackage{}, err
	}
	defer root.Close()
	titles, err := rootEntries(root, ".")
	if err != nil || len(titles) != 1 || !titles[0].IsDir() || len(titles[0].Name()) != 8 ||
		!xboxPackageName.MatchString(titles[0].Name()) {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	title := titles[0].Name()
	contentDir := path.Join(title, "00007000")
	content, err := rootEntries(root, title)
	if err != nil || len(content) != 1 || content[0].Name() != "00007000" || !content[0].IsDir() {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	entries, err := rootEntries(root, contentDir)
	if err != nil || len(entries) != 2 {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	var header string
	for _, entry := range entries {
		if entry.Type().IsRegular() && xboxPackageName.MatchString(entry.Name()) && len(entry.Name()) <= 37 {
			header = path.Join(contentDir, entry.Name())
		}
	}
	if header == "" {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	partsDir := header + ".data"
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return e.Name() == path.Base(partsDir) && e.IsDir()
	}) {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	fi, err := root.Stat(header)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < 0xad0e || fi.Size() > 1<<20 {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	pkg, ok := readXboxPackage(root, header, fi)
	if !ok || pkg.titleID == 0 || !strings.EqualFold(title, fmt.Sprintf("%08X", pkg.titleID)) {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	parts, err := rootEntries(root, partsDir)
	if err != nil || len(parts) != int(pkg.parts) {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	files := pkg.files(header, func(rel string) int64 {
		fi, err := root.Stat(rel)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<30 {
			return 0
		}
		return fi.Size()
	})
	if len(files) != len(parts)+1 {
		return "", nil, xboxPackage{}, fs.ErrInvalid
	}
	for i, part := range parts {
		if !part.Type().IsRegular() || part.Name() != fmt.Sprintf("Data%04d", i) {
			return "", nil, xboxPackage{}, fs.ErrInvalid
		}
	}
	return header, files, pkg, nil
}

func (idx *Index) convertedISO(rel string) bool {
	if idx.managed == nil {
		return false
	}
	file, exists := idx.files[hash(idx.Settings.Root+"\x00"+rel)]
	if !exists {
		return false
	}
	for _, rec := range idx.managed.records {
		if rec.SourceISO == rel && rec.SourceISOVersion == file.file.Version &&
			!rec.unavailable && idx.Xbox360GoD(rec.ID) != nil {
			return true
		}
	}
	return false
}

func (idx *Index) packXbox360ISO(ctx context.Context, dir string, game Game, prior managedGame,
	save func(managedGame) error, report taterpak.PackReporter) (result error) {
	if len(game.Files) != 1 || ext(game.Files[0].Name) != "iso" || !taterpak.Xbox360ConverterAvailable() {
		return fs.ErrInvalid
	}
	config := idx.Settings
	scratch := config.TaterPak.Directory
	if scratch == "" {
		scratch = os.TempDir()
	}
	tx, err := beginChange(dir, config.Root, scratch)
	if err != nil {
		return err
	}
	defer tx.finish(&result)
	config.TaterPak.Directory = tx.scratch
	sourceRel := idx.files[game.Files[0].ID].rel
	fi, err := tx.root.Lstat(sourceRel)
	if err != nil || !fi.Mode().IsRegular() || version(fi) != game.Files[0].Version || fi.Size() == 0 || fi.Size() > 128<<30 {
		return errChanged
	}
	input, err := tx.root.Open(sourceRel)
	if err != nil {
		return err
	}
	defer input.Close()
	stagedISO := filepath.Join(tx.scratch, "source.iso")
	staged, err := os.OpenFile(stagedISO, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(staged, hash), contextInput{ctx, input})
	closeErr := staged.Close()
	after, statErr := input.Stat()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if statErr != nil || !os.SameFile(fi, after) || version(fi) != version(after) || n != fi.Size() {
		return errChanged
	}
	if report != nil {
		report(taterpak.PackProgress{Phase: "converting"})
	}
	converted := filepath.Join(tx.scratch, "god")
	if err := os.Mkdir(converted, 0700); err != nil {
		return err
	}
	if err := taterpak.ConvertXbox360ISO(ctx, stagedISO, converted); err != nil {
		return err
	}
	header, files, pkg, err := convertedGoD(converted)
	if err != nil {
		return fmt.Errorf("invalid GoD output: %w", err)
	}
	game.XboxTitleID = pkg.titleID
	stem := strings.TrimSuffix(path.Base(sourceRel), path.Ext(sourceRel))
	base := path.Join(path.Dir(sourceRel), stem+" ["+fmt.Sprintf("%08X", pkg.titleID)+"]")
	toLibrary := func(rel string) string {
		return path.Join(base, strings.TrimPrefix(rel, path.Dir(path.Dir(header))+"/"))
	}
	rootHeader := toLibrary(header)
	for _, rel := range files {
		dest := toLibrary(rel)
		if !safe(dest) || !safe(targetName(dest)) {
			return fs.ErrInvalid
		}
		for _, target := range []string{dest, targetName(dest)} {
			if _, err := tx.root.Lstat(target); err == nil {
				return errUnchanged
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	stage, err := tx.root.OpenRoot(tx.work)
	if err != nil {
		return err
	}
	defer stage.Close()
	rec := managedGame{ID: hashStringGame(config.Root, rootHeader), System: "xbox360", Title: game.Title,
		Archive: targetName(rootHeader), SourceISO: sourceRel, SourceISOVersion: version(fi),
		Sources:       []taterpak.Member{{Name: path.Base(sourceRel), Size: n, SHA256: fmt.Sprintf("%x", hash.Sum(nil))}},
		LifetimeSaved: prior.LifetimeSaved, Restores: prior.Restores}
	for i, rel := range files {
		memberReport := func(p taterpak.PackProgress) {
			p.Member, p.Members = i+1, len(files)
			if report != nil {
				report(p)
			}
		}
		original, stored, err := taterpak.PackWithProgress(ctx, converted, []string{rel}, stage,
			config.TaterPak, packMetadata(game), memberReport)
		if err != nil {
			return err
		}
		a, err := taterpak.Inspect(ctx, config.Root, path.Join(tx.work, targetName(rel)))
		if err != nil {
			return err
		}
		if a.Source.Size() != stored || a.Bytes != original || len(a.Members) != 1 ||
			a.Members[0].Name != path.Base(rel) || a.Metadata.SourceBytes != original {
			return errChanged
		}
		memberReport(taterpak.PackProgress{Phase: "verifying"})
		if err := a.Verify(ctx); err != nil {
			return err
		}
		rec.Members = append(rec.Members, a.Members[0])
		rec.GoDArchives = append(rec.GoDArchives, targetName(toLibrary(rel)))
		rec.Original += original
		rec.Stored += stored
	}
	if report != nil {
		report(taterpak.PackProgress{Phase: "saving"})
	}
	for i, rel := range files {
		dest := rec.GoDArchives[i]
		if err := tx.root.MkdirAll(path.Dir(dest), 0755); err != nil {
			return err
		}
		if _, err := tx.publish(ctx, path.Join(tx.work, targetName(rel)), dest); err != nil {
			return err
		}
		a, err := taterpak.Inspect(ctx, config.Root, dest)
		if err != nil || !slices.Equal(a.Members, rec.Members[i:i+1]) {
			return errChanged
		}
	}
	if _, err := tx.check(ctx, sourceRel, rec.Sources[0]); err != nil {
		return err
	}
	if config.TaterPak.DeleteOriginals {
		if err := tx.take(sourceRel, fi); err != nil {
			return err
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

func hashStringGame(root, rel string) string {
	return hash(root + "\x00xbox360\x00" + rel)
}
