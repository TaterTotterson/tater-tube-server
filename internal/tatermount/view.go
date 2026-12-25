// Package tatermount presents archived games as playable files in Samba shares.
package tatermount

import (
	"context"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"golang.org/x/sync/singleflight"
)

type file struct {
	source     fs.FileInfo
	archive    *taterpak.Archive
	name       string
	size       int64
	virtualDir bool
	catalogID  string
	version    string
	modified   time.Time
	rawPath    string
}

func (f file) isDir() bool { return f.virtualDir || (f.source != nil && f.source.IsDir()) }

type listing struct {
	files   map[string]file
	packed  map[string]*taterpak.Archive
	names   []string
	expires time.Time
}

type View struct {
	Root         string
	Cache        *taterpak.Store
	mu           sync.Mutex
	dirs         map[string]*listing
	pending      singleflight.Group
	uploads      bool
	writes       sync.RWMutex
	imports      map[string]bool
	active       func() bool
	romCatalog   func() *gamelibrary.Index
	catalog      *gamelibrary.Index
	console      map[string]*listing
	refresh      func() *View
	consoleShare string
}

func (v *View) current() bool { return v.active == nil || v.active() }

func (v *View) invalidate(dir string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, key := range []string{dir, "\x00" + dir} {
		if previous := v.dirs[key]; previous != nil {
			expired := *previous
			expired.expires = time.Time{}
			v.dirs[key] = &expired
		}
	}
}

func (v *View) list(ctx context.Context, dir string) (*listing, error) {
	if !v.current() {
		if fresh := v.latestConsole(); fresh != nil {
			return fresh.consoleListing(dir)
		}
		return nil, fs.ErrNotExist
	}
	if v.catalog != nil {
		return v.consoleListing(dir)
	}
	if v.uploads {
		v.writes.RLock()
		defer v.writes.RUnlock()
	}
	key := dir
	disabled := v.Cache.Options().Disabled
	if disabled {
		key = "\x00" + dir
	}
	v.mu.Lock()
	found := v.dirs[key]
	v.mu.Unlock()
	if found != nil && time.Now().Before(found.expires) {
		return found, nil
	}
	result, err, _ := v.pending.Do(key, func() (any, error) {
		v.mu.Lock()
		found := v.dirs[key]
		v.mu.Unlock()
		if found != nil && time.Now().Before(found.expires) {
			return found, nil
		}
		root, err := os.OpenRoot(v.Root)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		children, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			return nil, err
		}
		d := &listing{files: map[string]file{}}
		var previous map[string]*taterpak.Archive
		if found != nil {
			previous = found.packed
		}
		reserved := map[string]bool{}
		var packed []string
		for _, child := range children {
			name := child.Name()
			if strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\:") {
				continue
			}
			reserved[strings.ToLower(name)] = true
			if !child.IsDir() && !child.Type().IsRegular() {
				continue
			}
			if child.Type().IsRegular() && strings.EqualFold(path.Ext(name), ".tpak") {
				if !disabled {
					packed = append(packed, name)
				}
				continue
			}
			info, err := child.Info()
			if err != nil {
				continue
			}
			d.files[name] = file{source: info, name: name, size: info.Size()}
		}
		if len(packed) > 0 {
			d.packed = make(map[string]*taterpak.Archive, len(packed))
		}
		var catalog *gamelibrary.Index
		if len(packed) > 0 && v.romCatalog != nil {
			catalog = v.romCatalog()
		}
		for _, p := range packed {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			rel := path.Join(dir, p)
			cached := previous[rel]
			if cached == nil && catalog != nil {
				cached = catalog.ArchiveSource(rel)
			}
			a, err := taterpak.RefreshInRoot(ctx, root, rel, cached)
			if err != nil {
				continue
			}
			d.packed[rel] = a
			collision := false
			for _, m := range a.Members {
				if reserved[strings.ToLower(m.Name)] {
					collision = true
				}
			}
			if collision {
				continue
			}
			for _, m := range a.Members {
				reserved[strings.ToLower(m.Name)] = true
				d.files[m.Name] = file{source: a.Source, name: m.Name, size: m.Size, archive: a}
			}
		}
		for name := range d.files {
			d.names = append(d.names, name)
		}
		slices.Sort(d.names)
		d.expires = time.Now().Add(30 * time.Second)
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.dirs == nil {
			v.dirs = map[string]*listing{}
		}
		if len(v.dirs) >= 512 {
			for name, old := range v.dirs {
				if time.Now().After(old.expires) {
					delete(v.dirs, name)
				}
			}
			if len(v.dirs) >= 512 {
				clear(v.dirs)
			}
		}
		v.dirs[key] = d
		return d, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*listing), nil
}

func (v *View) open(ctx context.Context, rel string, item file) (taterpak.ReadHandle, error) {
	if !v.current() {
		if fresh := v.latestConsole(); fresh != nil {
			list, err := fresh.consoleListing(path.Dir(rel))
			if err == nil {
				if next, exists := list.files[path.Base(rel)]; exists && item.sameConsoleFile(next) {
					return fresh.open(ctx, rel, next)
				}
			}
		}
		return nil, fs.ErrNotExist
	}
	if item.catalogID != "" {
		handle, _, err := v.catalog.OpenConsoleFile(ctx, item.catalogID, v.Cache)
		return handle, err
	}
	if item.rawPath != "" {
		rel = item.rawPath
	}
	if item.archive != nil {
		return v.Cache.Open(ctx, item.archive, item.name, true)
	}
	f, err := os.OpenInRoot(v.Root, rel)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(fi, item.source) || fi.Size() != item.size || !fi.ModTime().Equal(item.source.ModTime()) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}
