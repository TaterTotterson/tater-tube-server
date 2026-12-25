package tatermount

import (
	"io/fs"
	"os"
	"path"
	"slices"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

func newConsoleView(idx *gamelibrary.Index, cache *taterpak.Store, share string, files []gamelibrary.ConsoleFile) *View {
	view := &View{Root: idx.Settings.Root, Cache: cache, catalog: idx, console: make(map[string]*listing), consoleShare: share}
	add := func(dir, name string, item file) {
		if view.console[dir] == nil {
			view.console[dir] = &listing{files: make(map[string]file)}
		}
		list := view.console[dir]
		if _, exists := list.files[name]; !exists {
			list.files[name] = item
			list.names = append(list.names, name)
		}
	}
	for _, entry := range files {
		parent, name := path.Dir(entry.Path), path.Base(entry.Path)
		add(parent, name, file{
			catalogID: entry.File.ID, version: entry.File.Version, modified: entry.Modified,
			rawPath: entry.Raw, size: entry.File.Size,
		})
		for parent != "." {
			base := path.Dir(parent)
			if list := view.console[base]; list != nil && list.files[path.Base(parent)].virtualDir {
				break
			}
			add(base, path.Base(parent), file{virtualDir: true})
			parent = base
		}
	}
	for _, list := range view.console {
		slices.Sort(list.names)
	}
	return view
}

func (v *View) latestConsole() *View {
	if v.refresh != nil {
		if next := v.refresh(); next != nil && next.current() && next.Root == v.Root {
			return next
		}
	}
	return nil
}

func (f file) sameConsoleFile(other file) bool {
	if f.catalogID != "" {
		return f.catalogID == other.catalogID && f.version == other.version
	}
	return f.rawPath != "" && f.rawPath == other.rawPath && os.SameFile(f.source, other.source) &&
		f.size == other.size && f.source.ModTime().Equal(other.source.ModTime())
}

func (v *View) consoleListing(dir string) (*listing, error) {
	list := v.console[dir]
	if list == nil {
		return nil, fs.ErrNotExist
	}
	for _, item := range list.files {
		if item.rawPath != "" {
			return v.extractedListing(list)
		}
	}
	return list, nil
}

// The catalog need only retain the paths of extracted disc files. Recheck
// the regular file and capture its identity when an SMB client looks it up.
func (v *View) extractedListing(list *listing) (*listing, error) {
	root, err := os.OpenRoot(v.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	result := &listing{files: make(map[string]file, len(list.files))}
	for _, name := range list.names {
		item := list.files[name]
		if item.rawPath != "" {
			info, err := root.Lstat(item.rawPath)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			item.source, item.size = info, info.Size()
		}
		result.names = append(result.names, name)
		result.files[name] = item
	}
	return result, nil
}
