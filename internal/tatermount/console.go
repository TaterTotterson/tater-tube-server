package tatermount

import (
	"io/fs"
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
			size: entry.File.Size,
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
	return f.catalogID != "" && f.catalogID == other.catalogID && f.version == other.version
}

func (v *View) consoleListing(dir string) (*listing, error) {
	list := v.console[dir]
	if list == nil {
		return nil, fs.ErrNotExist
	}
	return list, nil
}
