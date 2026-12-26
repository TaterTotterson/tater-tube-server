package gamelibrary

import (
	"context"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
)

type downloadSource struct {
	archive *taterpak.Archive
	raw     fs.FileInfo
}

// ArchiveSource supplies immutable scan metadata for a physical archive path.
// Callers recheck the source file before projecting its members.
func (idx *Index) ArchiveSource(rel string) *taterpak.Archive {
	return idx.sourcePaks[rel]
}

// A dashboard download can only address a game in the current catalog.
// The client never supplies a filesystem path or an individual backup name.
func (idx *Index) DownloadFiles(id string) []File {
	if g := idx.games[id]; g != nil {
		return slices.Clone(g.Files)
	}
	return nil
}

// XboxDisc describes the disc served by the install endpoints. On CCI
// sets the version covers every part, so a changed part invalidates a resume.
func (idx *Index) XboxDisc(id string) (File, bool) {
	g := idx.games[id]
	if g == nil || g.System != "xbox" || len(g.Files) == 0 {
		return File{}, false
	}
	first := g.Files[0]
	if ext(first.Name) == "cci" {
		stem, _ := xboxdisc.CCIName(first.Name)
		disc := File{ID: first.ID, Name: stem + ".iso"}
		var versions strings.Builder
		for _, part := range g.Files {
			disc.Size += part.Size
			versions.WriteString(part.ID)
			versions.WriteByte(0)
			versions.WriteString(part.Version)
			versions.WriteByte(0)
		}
		disc.Version = hash(versions.String())
		return disc, true
	}
	if len(g.Files) != 1 || !slices.Contains([]string{"iso", "xiso", "cso"}, ext(first.Name)) {
		return File{}, false
	}
	return first, true
}

// XboxBrowseFiles keeps the original Xbox's one-disc catalog contract.
// The regular catalog and file download endpoints still expose the real files.
func (idx *Index) XboxBrowseFiles(game Game) []File {
	if game.System == "xbox" && len(game.Files) > 0 && ext(game.Files[0].Name) == "cci" {
		if disc, ok := idx.XboxDisc(game.ID); ok {
			return []File{disc}
		}
	}
	return game.Files
}

func (idx *Index) DownloadArchive(ctx context.Context, id string) (io.ReadCloser, File, error) {
	g := idx.games[id]
	if g == nil || idx.managed == nil || len(g.Files) == 0 || !idx.IsPacked(g.Files[0].ID) {
		return nil, File{}, fs.ErrNotExist
	}
	r, ok := idx.managed.records[id]
	if !ok || r.Restored || r.unavailable || len(r.GoDArchives) > 0 {
		return nil, File{}, fs.ErrNotExist
	}
	rel := idx.files[g.Files[0].ID].rel
	a := idx.packed[rel]
	if cached, ok := idx.cachedPaks[rel]; ok {
		var err error
		a, err = taterpak.Inspect(ctx, idx.Settings.Root, cached.Rel)
		if err != nil {
			return nil, File{}, err
		}
	}
	if a == nil || a.Rel != r.Archive || !slices.Equal(a.Members, r.Members) || a.Source.Size() != r.Stored {
		return nil, File{}, fs.ErrNotExist
	}
	f, err := a.OpenArchive()
	if err != nil {
		return nil, File{}, err
	}
	return f, File{Name: path.Base(a.Rel), Size: a.Source.Size()}, nil
}

func (idx *Index) DownloadGoDArchives(id string) []File {
	g := idx.games[id]
	if g == nil || idx.managed == nil {
		return nil
	}
	r := idx.managed.records[id]
	if r.Restored || r.unavailable || len(r.GoDArchives) == 0 || !idx.packedGoD(*g) {
		return nil
	}
	files := slices.Clone(g.Files)
	for i, file := range files {
		rel := idx.files[file.ID].rel
		if a := idx.packed[rel]; a != nil {
			files[i].Size = a.Source.Size()
		} else {
			files[i].Size = idx.cachedPaks[rel].Stored
		}
		files[i].Name = targetName(file.Name)
	}
	return files
}

func (idx *Index) OpenGoDArchive(ctx context.Context, id string) (io.ReadCloser, File, error) {
	e, a, err := idx.resolveDownload(ctx, id)
	if err != nil {
		return nil, File{}, err
	}
	if a == nil || len(a.Members) != 1 || a.Members[0].Name != path.Base(e.rel) {
		return nil, File{}, fs.ErrNotExist
	}
	f, err := a.OpenArchive()
	return f, File{Name: path.Base(targetName(e.rel)), Size: a.Source.Size()}, err
}

func (idx *Index) IsPacked(id string) bool {
	e, ok := idx.files[id]
	return ok && e.root == idx.Settings.Root && (idx.packed[e.rel] != nil || idx.cachedPaks[e.rel].Rel != "")
}

func (idx *Index) Download(ctx context.Context, id string, cache *taterpak.Store) (taterpak.ReadHandle, File, error) {
	return idx.download(ctx, id, cache, false)
}

func (idx *Index) download(ctx context.Context, id string, cache *taterpak.Store, seek bool) (taterpak.ReadHandle, File, error) {
	e, a, err := idx.resolveDownload(ctx, id)
	if err != nil {
		return nil, File{}, err
	}
	if a == nil {
		return openEntry(e)
	}
	r, err := cache.Open(ctx, a, path.Base(e.rel), seek)
	return r, e.file, err
}

// StreamDownload supplies sequential player and browser downloads. Consumers
// that address arbitrary offsets can still open the same catalog entry with Download.
func (idx *Index) StreamDownload(ctx context.Context, id string, cache *taterpak.Store) (io.ReadCloser, File, error) {
	e, a, err := idx.resolveDownload(ctx, id)
	if err != nil {
		return nil, File{}, err
	}
	if a == nil {
		return openEntry(e)
	}
	r, err := cache.OpenStream(ctx, a, path.Base(e.rel))
	return r, e.file, err
}

func (idx *Index) resolveDownload(ctx context.Context, id string) (entry, *taterpak.Archive, error) {
	e, found := idx.files[id]
	if !found {
		return entry{}, nil, fs.ErrNotExist
	}
	if idx.managed != nil {
		if source, ok := idx.managed.moves.Load(id); ok {
			if e.root != idx.Settings.Root {
				return entry{}, nil, fs.ErrNotExist
			}
			next := source.(downloadSource)
			if next.archive == nil {
				e.file.Version = version(next.raw)
			}
			return e, next.archive, nil
		}
	}
	if !idx.IsPacked(id) {
		return e, nil, nil
	}
	a := idx.packed[e.rel]
	if saved, ok := idx.cachedPaks[e.rel]; ok {
		// A disk snapshot cannot retain the identity of an open file.
		// Reinspect the archive and verify this member before serving it.
		current, err := taterpak.Refresh(ctx, e.root, saved.Rel, nil)
		if err != nil {
			return entry{}, nil, err
		}
		m, ok := current.Member(path.Base(e.rel))
		if !ok || m.SHA256 != e.file.Version || m.Size != e.file.Size {
			return entry{}, nil, fs.ErrNotExist
		}
		a = current
	}
	return e, a, nil
}
