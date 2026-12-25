package gamelibrary

import (
	"context"
	"io"
	"io/fs"
	"path"
	"slices"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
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

// XboxDisc resolves only an original Xbox game's indexed disc member.
func (idx *Index) XboxDisc(id string) (File, bool) {
	g := idx.games[id]
	if g == nil || g.System != "xbox" || len(g.Files) != 1 ||
		!slices.Contains([]string{"iso", "xiso", "cso"}, ext(g.Files[0].Name)) {
		return File{}, false
	}
	return g.Files[0], true
}

func (idx *Index) DownloadArchive(ctx context.Context, id string) (io.ReadCloser, File, error) {
	g := idx.games[id]
	if g == nil || idx.managed == nil || len(g.Files) == 0 || !idx.IsPacked(g.Files[0].ID) {
		return nil, File{}, fs.ErrNotExist
	}
	r, ok := idx.managed.records[id]
	if !ok || r.Restored || r.unavailable {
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

func (idx *Index) IsPacked(id string) bool {
	e, ok := idx.files[id]
	return ok && e.root == idx.Settings.Root && (idx.packed[e.rel] != nil || idx.cachedPaks[e.rel].Rel != "")
}

func (idx *Index) Download(ctx context.Context, id string, cache *taterpak.Store) (taterpak.ReadHandle, File, error) {
	return idx.download(ctx, id, cache, false)
}

func (idx *Index) download(ctx context.Context, id string, cache *taterpak.Store, seek bool) (taterpak.ReadHandle, File, error) {
	if idx.managed != nil {
		if source, ok := idx.managed.moves.Load(id); ok {
			e, found := idx.files[id]
			if !found || e.root != idx.Settings.Root {
				return nil, File{}, fs.ErrNotExist
			}
			next := source.(downloadSource)
			if next.archive != nil {
				r, err := cache.Open(ctx, next.archive, path.Base(e.rel), seek)
				return r, e.file, err
			}
			e.file.Version = version(next.raw)
			return openEntry(e)
		}
	}
	if !idx.IsPacked(id) {
		return idx.Open(id)
	}
	e := idx.files[id]
	a := idx.packed[e.rel]
	if saved, ok := idx.cachedPaks[e.rel]; ok {
		// A disk snapshot cannot retain the identity of an open file.
		// Reinspect the archive and verify this member before serving it.
		current, err := taterpak.Refresh(ctx, e.root, saved.Rel, nil)
		if err != nil {
			return nil, File{}, err
		}
		m, ok := current.Member(path.Base(e.rel))
		if !ok || m.SHA256 != e.file.Version || m.Size != e.file.Size {
			return nil, File{}, fs.ErrNotExist
		}
		a = current
	}
	r, err := cache.Open(ctx, a, path.Base(e.rel), seek)
	return r, e.file, err
}
