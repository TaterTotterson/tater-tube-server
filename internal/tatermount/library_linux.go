package tatermount

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	fusefs "github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

var libraryRoutes = []string{netiso.ROMSharePath, "", netiso.ConnectXPath, netiso.MiSTerPath}

// Samba uses fixed mount destinations. The Go server resolves each
// destination against the current Game Library.
type libraryNode struct {
	fusefs.Inode
	games    *gamelibrary.Library
	dataDir  string
	mu       sync.Mutex
	roms     *View
	index    *gamelibrary.Index
	consoles map[string]*View
}

func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

func (n *libraryNode) view(route string) (*View, fs.FileInfo, error) {
	idx, _ := n.games.Snapshot()
	if idx == nil || idx.Settings.Root == "" {
		return nil, nil, fs.ErrNotExist
	}
	root, err := filepath.EvalSymlinks(idx.Settings.Root)
	if err != nil {
		return nil, nil, err
	}
	if within(root, n.dataDir) || within(n.dataDir, root) ||
		within("/run/tatermount", root) || within(root, "/run/tatermount") {
		return nil, nil, fs.ErrPermission
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, nil, fs.ErrNotExist
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	current, _ := n.games.Snapshot()
	if current == nil || current.Settings.Root != idx.Settings.Root {
		return nil, nil, syscall.EAGAIN
	}
	// A scan can publish while the root is being checked. A new catalog
	// for that same root is safe to use without failing the lookup.
	idx = current
	if route == netiso.ROMSharePath {
		uploads := unix.Access(root, unix.W_OK) == nil
		if n.roms == nil || n.roms.Root != root || n.roms.uploads != uploads || !n.roms.current() {
			configuredRoot := idx.Settings.Root
			n.roms = &View{
				Root: root, Cache: &n.games.Paks, uploads: uploads,
				active: func() bool {
					current, _ := n.games.Snapshot()
					return current != nil && current.Settings.Root == configuredRoot
				},
				romCatalog: func() *gamelibrary.Index {
					current, _ := n.games.Snapshot()
					return current
				},
			}
		}
		return n.roms, info, nil
	}
	if n.index != idx {
		n.consoles = make(map[string]*View)
		for route, entries := range idx.ConsoleShares() {
			if len(entries) > 0 {
				view := newConsoleView(idx, &n.games.Paks, path.Base(netiso.LibraryShareRoot(route)), entries)
				view.Root = root
				view.active = func() bool {
					current, _ := n.games.Snapshot()
					return current == idx
				}
				view.refresh = func() *View {
					current, _, _ := n.view(route)
					return current
				}
				n.consoles[route] = view
			}
		}
		n.index = idx
	}
	if view := n.consoles[route]; view != nil {
		return view, info, nil
	}
	return nil, nil, fs.ErrNotExist
}

func (n *libraryNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	for _, route := range libraryRoutes {
		if path.Base(netiso.LibraryShareRoot(route)) != name {
			continue
		}
		view, info, err := n.view(route)
		if err != nil {
			return nil, fusefs.ToErrno(err)
		}
		child := &node{view: view, rel: ".", item: file{source: info}}
		child.attributes(&out.Attr)
		return n.NewInode(ctx, child, child.stableAttr()), 0
	}
	return nil, syscall.ENOENT
}

func (n *libraryNode) Readdir(context.Context) (fusefs.DirStream, syscall.Errno) {
	var entries []fuse.DirEntry
	for _, route := range libraryRoutes {
		if view, _, err := n.view(route); err == nil && view != nil {
			entries = append(entries, fuse.DirEntry{Name: path.Base(netiso.LibraryShareRoot(route)), Mode: syscall.S_IFDIR})
		}
	}
	return fusefs.NewListDirStream(entries), 0
}
