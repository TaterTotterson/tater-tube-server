package tatermount

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"syscall"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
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
	if item.source.IsDir() {
		if n.view.uploads {
			return fuse.S_IFDIR | 0755
		}
		return fuse.S_IFDIR | 0555
	}
	return fuse.S_IFREG | 0444
}
func (n *node) attributes(out *fuse.Attr) {
	out.Mode = n.mode(n.item)
	out.Size = uint64(n.item.size)
	out.Blocks = (out.Size + 511) / 512
	out.Nlink = 1
	t := n.item.source.ModTime()
	out.SetTimes(&t, &t, &t)
}
func (n *node) Getattr(ctx context.Context, h fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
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
		entries = append(entries, fuse.DirEntry{Name: name, Mode: n.mode(l.files[name])})
	}
	return fs.NewListDirStream(entries), 0
}
func (n *node) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	l, err := n.view.list(ctx, n.rel)
	if err != nil {
		return nil, fs.ToErrno(err)
	}
	item, ok := l.files[name]
	if !ok {
		return nil, syscall.ENOENT
	}
	child := &node{view: n.view, rel: path.Join(n.rel, name), item: item}
	child.attributes(&out.Attr)
	return n.NewInode(ctx, child, fs.StableAttr{Mode: child.mode(item) & syscall.S_IFMT}), 0
}

type opened struct{ h taterpak.ReadHandle }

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
	h, err := n.view.open(ctx, n.rel, item)
	if err != nil {
		slog.Warn("TaterMount open failed", "game", n.rel, "error", err)
		return nil, 0, syscall.EIO
	}
	return &opened{h}, fuse.FOPEN_DIRECT_IO, 0
}
func (f *opened) Read(ctx context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := f.h.ReadAt(dest, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, syscall.EIO
	}
	return fuse.ReadResultData(dest[:n]), 0
}
func (f *opened) Release(context.Context) syscall.Errno { f.h.Close(); return 0 }

func mount(root, target string, store *taterpak.Store) (*fuse.Server, error) {
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() {
		return nil, os.ErrInvalid
	}
	view := &View{Root: root, Cache: store}
	options := []string{"noexec", "nodev", "nosuid", "default_permissions"}
	view.uploads = root == netiso.ROMRoot && unix.Access(root, unix.W_OK) == nil
	if !view.uploads {
		options = append(options, "ro")
	}
	n := &node{view: view, rel: ".", item: file{source: fi}}
	ttl := time.Second
	return fs.Mount(target, n, &fs.Options{UID: uint32(os.Getuid()), GID: uint32(os.Getgid()), AttrTimeout: &ttl, EntryTimeout: &ttl, MountOptions: fuse.MountOptions{
		FsName: "TaterMount", Name: "tatermount", AllowOther: true, Options: options,
	}})
}

// Only fixed paths selected by the operator may become shares. The server
// runs as abc and uses fusermount3. No device or mount access is needed for HTTP.
func Start(ctx context.Context, store *taterpak.Store) {
	if !netiso.MountEnabled() {
		return
	}
	for _, source := range []string{netiso.Root, netiso.MiSTerRoot, netiso.ROMRoot} {
		if _, err := os.Stat(source); os.IsNotExist(err) {
			continue
		}
		dest := netiso.ShareRoot(source)
		server, err := mount(source, dest, store)
		if err != nil {
			slog.Error("TaterMount unavailable", "root", source, "error", err)
			continue
		}
		slog.Info("Serving TaterMount share", "root", source)
		go func() {
			<-ctx.Done()
			if err := server.Unmount(); err != nil {
				slog.Warn("TaterMount unmount failed", "error", err)
			}
		}()
	}
}
