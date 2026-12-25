package tatermount

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"sync"
	"syscall"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type node struct {
	fs.Inode
	view    *View
	rel     string
	item    file
	created bool
	staged  string
}

func (n *node) mode(item file) uint32 {
	if item.isDir() {
		if n.view.uploads {
			return fuse.S_IFDIR | 0755
		}
		return fuse.S_IFDIR | 0555
	}
	return fuse.S_IFREG | 0444
}

func (n *node) stableAttr() fs.StableAttr {
	attr := fs.StableAttr{Mode: n.mode(n.item) & syscall.S_IFMT}
	if n.view.consoleShare != "" {
		// Keep the file number Samba sees stable after FUSE expires a lookup
		// or the catalog is scanned again.
		identity := []byte(n.view.consoleShare + "\x00" + n.view.Root + "\x00" + n.rel + "\x00" + n.item.version)
		if n.item.rawPath != "" && n.item.source != nil {
			// ConnectX also exposes extracted game files that are not in the
			// catalog. Use the backing file identity and current metadata.
			stat := n.item.source.Sys().(*syscall.Stat_t)
			identity = binary.LittleEndian.AppendUint64(identity, uint64(stat.Dev))
			identity = binary.LittleEndian.AppendUint64(identity, stat.Ino)
			identity = binary.LittleEndian.AppendUint64(identity, uint64(n.item.size))
			identity = binary.LittleEndian.AppendUint64(identity, uint64(n.item.source.ModTime().UnixNano()))
		}
		sum := sha256.Sum256(identity)
		// Leave the root inode and go-fuse's automatic range unused.
		attr.Ino = 2 + binary.LittleEndian.Uint64(sum[:8])%((1<<63)-2)
		// Use the new snapshot's handlers while keeping the file number
		// Samba sees unchanged.
		attr.Gen = uint64(n.view.catalog.Scanned.UnixNano())
	}
	return attr
}

func (n *node) attributes(out *fuse.Attr) {
	out.Mode = n.mode(n.item)
	out.Size = uint64(n.item.size)
	out.Blocks = (out.Size + 511) / 512
	out.Nlink = 1
	t := time.Time{}
	if n.item.source != nil {
		t = n.item.source.ModTime()
	} else if !n.item.modified.IsZero() {
		t = n.item.modified
	} else if n.view.catalog != nil {
		t = n.view.catalog.Scanned
	}
	out.SetTimes(&t, &t, &t)
}
func (n *node) Getattr(ctx context.Context, h fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	if h == nil && !n.view.current() {
		fresh := n.view.latestConsole()
		if fresh == nil {
			return syscall.ESTALE
		}
		if n.rel != "." {
			list, err := fresh.consoleListing(path.Dir(n.rel))
			if err != nil {
				return fs.ToErrno(err)
			}
			item, ok := list.files[path.Base(n.rel)]
			if !ok || item.isDir() != n.item.isDir() || (!item.isDir() && !n.item.sameConsoleFile(item)) {
				return syscall.ESTALE
			}
			current := node{view: fresh, item: item}
			current.attributes(&out.Attr)
			return 0
		}
	}
	if n.created {
		if open, ok := h.(fs.FileGetattrer); ok {
			return open.Getattr(ctx, out)
		}
		rel := n.rel
		if n.staged != "" {
			rel = n.staged
		}
		info, err := n.view.statUpload(rel)
		if err != nil {
			return fs.ToErrno(err)
		}
		out.FromStat(info.Sys().(*syscall.Stat_t))
		out.Mode = n.mode(n.item)
		return 0
	}
	n.attributes(&out.Attr)
	return 0
}
func (n *node) Statfs(ctx context.Context, out *fuse.StatfsOut) syscall.Errno {
	var s syscall.Statfs_t
	if err := syscall.Statfs(n.view.Root, &s); err != nil {
		return fs.ToErrno(err)
	}
	out.Blocks = s.Blocks
	out.Bfree = s.Bfree
	out.Bavail = s.Bavail
	out.Files = s.Files
	out.Ffree = s.Ffree
	out.Bsize = uint32(s.Bsize)
	out.Frsize = out.Bsize
	out.NameLen = 255
	return 0
}
func (n *node) Readdir(ctx context.Context) (fs.DirStream, syscall.Errno) {
	l, err := n.view.list(ctx, n.rel)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	entries := make([]fuse.DirEntry, 0, len(l.names))
	for _, name := range l.names {
		item := l.files[name]
		entry := fuse.DirEntry{Name: name, Mode: n.mode(item)}
		if n.view.consoleShare != "" {
			child := node{view: n.view, rel: path.Join(n.rel, name), item: item}
			entry.Ino = child.stableAttr().Ino
		}
		entries = append(entries, entry)
	}
	return fs.NewListDirStream(entries), 0
}
func (n *node) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	view := n.view
	if view.consoleShare != "" && !view.current() {
		view = view.latestConsole()
		if view == nil {
			return nil, syscall.ENOENT
		}
	}
	l, err := view.list(ctx, n.rel)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	item, ok := l.files[name]
	if !ok {
		return nil, syscall.ENOENT
	}
	child := &node{view: view, rel: path.Join(n.rel, name), item: item}
	child.attributes(&out.Attr)
	return n.NewInode(ctx, child, child.stableAttr()), 0
}

type opened struct {
	io.Closer
	rel          string
	readAt       func(context.Context, []byte, int64) (int, error)
	logReadError sync.Once
}

func (n *node) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	if n.staged != "" {
		return nil, 0, syscall.ENOENT
	}
	if flags&(syscall.O_ACCMODE|syscall.O_TRUNC|syscall.O_CREAT) != 0 {
		return nil, 0, syscall.EROFS
	}
	item := n.item
	if n.created {
		info, err := n.view.statUpload(n.rel)
		if err != nil || !os.SameFile(info, n.item.source) {
			return nil, 0, syscall.ENOENT
		}
		item.source, item.size = info, info.Size()
	}
	var handle *opened
	var err error
	if n.view.romCatalog != nil && item.archive != nil && n.view.current() {
		var h *taterpak.DeferredMember
		h, err = n.view.Cache.OpenDeferred(item.archive, item.name)
		if err == nil {
			handle = &opened{Closer: h, readAt: h.ReadAt}
		}
	} else {
		var h taterpak.ReadHandle
		h, err = n.view.open(ctx, n.rel, item)
		if err == nil {
			handle = &opened{Closer: h, readAt: func(_ context.Context, dst []byte, off int64) (int, error) {
				return h.ReadAt(dst, off)
			}}
		}
	}
	if err != nil {
		slog.Warn("TaterMount open failed", "game", n.rel, "error", err)
		return nil, 0, syscall.EIO
	}
	handle.rel = n.rel
	return handle, fuse.FOPEN_DIRECT_IO, 0
}
func (f *opened) Read(ctx context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := f.readAt(ctx, dest, off)
	if err != nil && !errors.Is(err, io.EOF) {
		if ctx.Err() == nil {
			f.logReadError.Do(func() {
				slog.WarnContext(ctx, "TaterMount read failed", "game", f.rel, "offset", off, "error", err)
			})
		}
		return nil, syscall.EIO
	}
	return fuse.ReadResultData(dest[:n]), 0
}
func (f *opened) Release(context.Context) syscall.Errno { f.Close(); return 0 }

func mount(target string, root fs.InodeEmbedder, readOnly bool) (*fuse.Server, error) {
	options := []string{"noexec", "nodev", "nosuid", "default_permissions"}
	if readOnly {
		options = append(options, "ro")
	}
	ttl := time.Second
	return fs.Mount(target, root, &fs.Options{UID: uint32(os.Getuid()), GID: uint32(os.Getgid()), AttrTimeout: &ttl, EntryTimeout: &ttl, MountOptions: fuse.MountOptions{
		FsName: "TaterMount", Name: "tatermount", AllowOther: true, Options: options,
	}})
}

// The server runs as abc and uses fusermount3. Samba sees fixed mount
// destinations while the unprivileged server reads the selected library.
func Start(ctx context.Context, games *gamelibrary.Library, dataDir string) {
	if !netiso.MountEnabled() {
		return
	}
	start := func(target string, root fs.InodeEmbedder, readOnly bool) {
		server, err := mount(target, root, readOnly)
		if err != nil {
			slog.Error("TaterMount unavailable", "target", target, "error", err)
			return
		}
		slog.Info("Serving TaterMount share", "target", target)
		go func() {
			<-ctx.Done()
			if err := server.Unmount(); err != nil {
				slog.Warn("TaterMount unmount failed", "target", target, "error", err)
			}
		}()
	}
	start(netiso.LibraryMount, &libraryNode{games: games, dataDir: dataDir}, false)
	for _, source := range []string{netiso.Root, netiso.MiSTerRoot} {
		info, err := os.Lstat(source)
		if err != nil || !info.IsDir() {
			continue
		}
		view := &View{Root: source, Cache: &games.Paks}
		start(netiso.ShareRoot(source), &node{view: view, rel: ".", item: file{source: info}}, true)
	}
}
