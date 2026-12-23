package tatermount

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/google/uuid"
	fusefs "github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

func validUploadName(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") &&
		!strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") &&
		!strings.ContainsAny(name, "/\\:*?\"<>|") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (v *View) statUpload(rel string) (fs.FileInfo, error) {
	root, err := os.OpenRoot(v.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(rel)
}

type uploadIO interface {
	fusefs.FileReader
	fusefs.FileWriter
	fusefs.FileFlusher
	fusefs.FileFsyncer
	fusefs.FileGetattrer
	fusefs.FileSetattrer
	fusefs.FileReleaser
	fusefs.FileAllocater
}

type uploadHandle struct {
	uploadIO
	view   *View
	rel    string
	staged string

	mu     sync.Mutex
	sealed bool
	result syscall.Errno
}

func (h *uploadHandle) Write(ctx context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sealed {
		return 0, syscall.EROFS
	}
	return h.uploadIO.Write(ctx, data, off)
}

func (h *uploadHandle) Setattr(ctx context.Context, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sealed {
		return syscall.EROFS
	}
	return h.uploadIO.Setattr(ctx, in, out)
}

func (h *uploadHandle) Allocate(ctx context.Context, off, size uint64, mode uint32) syscall.Errno {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sealed {
		return syscall.EROFS
	}
	return h.uploadIO.Allocate(ctx, off, size, mode)
}

func (h *uploadHandle) Flush(ctx context.Context) syscall.Errno {
	if h.staged == "" {
		return h.uploadIO.Flush(ctx)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sealed {
		return h.result
	}
	h.sealed = true
	// Flush runs on close and can report a rejected import to the SMB client.
	// Freeze the handle before checking the archive, including duplicated FDs.
	var err error
	if errno := h.uploadIO.Fsync(ctx, 0); errno != 0 {
		err = errno
	} else {
		err = h.publishArchive(ctx)
	}
	if err != nil {
		slog.Warn("ROM Share archive upload failed", "game", h.rel, "error", err)
		switch {
		case errors.Is(err, fs.ErrExist):
			h.result = syscall.EEXIST
		case errors.Is(err, fs.ErrInvalid):
			h.result = syscall.EINVAL
		case !errors.As(err, &h.result) || h.result == syscall.ENOSYS:
			// Returning ENOSYS disables all later FUSE flush calls on this mount.
			h.result = syscall.EIO
		}
	}
	return h.result
}

func (h *uploadHandle) publishArchive(ctx context.Context) error {
	a, err := taterpak.Inspect(ctx, h.view.Root, h.staged)
	if err != nil {
		return err
	}
	names := []string{path.Base(h.rel)}
	for _, member := range a.Members {
		if !validUploadName(member.Name) {
			return fs.ErrInvalid
		}
		names = append(names, member.Name)
	}
	if err := a.Verify(ctx); err != nil {
		return err
	}
	h.view.writes.Lock()
	defer h.view.writes.Unlock()
	root, err := os.OpenRoot(h.view.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := h.view.checkDestination(ctx, root, path.Dir(h.rel), names); err != nil {
		return err
	}
	current, err := root.Lstat(h.staged)
	if err != nil {
		return err
	}
	if !os.SameFile(current, a.Source) || current.Size() != a.Source.Size() ||
		!current.ModTime().Equal(a.Source.ModTime()) {
		return syscall.EAGAIN
	}
	_, err = taterpak.Publish(ctx, root, h.staged, h.rel)
	if err == nil {
		h.view.invalidate(path.Dir(h.rel))
	}
	return err
}

func (h *uploadHandle) Release(ctx context.Context) syscall.Errno {
	err := h.uploadIO.Release(ctx)
	h.view.writes.Lock()
	defer h.view.writes.Unlock()
	if h.staged != "" {
		if root, openErr := os.OpenRoot(h.view.Root); openErr == nil {
			_ = root.Remove(h.staged)
			root.Close()
		}
		delete(h.view.imports, strings.ToLower(h.rel))
	}
	h.view.invalidate(path.Dir(h.rel))
	return err
}

func (v *View) createUpload(ctx context.Context, rel string, flags int) (*uploadHandle, fs.FileInfo, error) {
	if !v.current() {
		return nil, nil, syscall.ESTALE
	}
	if !v.uploads {
		return nil, nil, syscall.EROFS
	}
	v.writes.Lock()
	defer v.writes.Unlock()
	key := strings.ToLower(rel)
	if v.imports[key] {
		return nil, nil, fs.ErrExist
	}
	root, err := os.OpenRoot(v.Root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	if err := v.checkDestination(ctx, root, path.Dir(rel), []string{path.Base(rel)}); err != nil {
		return nil, nil, err
	}
	target := rel
	handle := &uploadHandle{view: v, rel: rel}
	if strings.EqualFold(path.Ext(rel), ".tpak") {
		target = path.Join(path.Dir(rel), ".taterpak-upload-"+uuid.NewString())
		handle.staged = target
	}
	f, err := root.OpenFile(target, flags|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW, 0644)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	ready := false
	defer func() {
		if !ready {
			_ = root.Remove(target)
		}
	}()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	handle.uploadIO = fusefs.NewLoopbackFile(fd).(uploadIO)
	if handle.staged != "" {
		if v.imports == nil {
			v.imports = make(map[string]bool)
		}
		v.imports[key] = true
	} else {
		v.invalidate(path.Dir(rel))
	}
	ready = true
	return handle, fi, nil
}

func (n *node) Create(ctx context.Context, name string, flags, _ uint32, out *fuse.EntryOut) (*fusefs.Inode, fusefs.FileHandle, uint32, syscall.Errno) {
	if !validUploadName(name) {
		return nil, nil, 0, syscall.EINVAL
	}
	rel := path.Join(n.rel, name)
	h, fi, err := n.view.createUpload(ctx, rel, int(flags))
	if err != nil {
		return nil, nil, 0, fusefs.ToErrno(err)
	}
	child := &node{view: n.view, rel: rel, item: file{source: fi, name: name}, created: true, staged: h.staged}
	child.attributes(&out.Attr)
	return n.NewInode(ctx, child, fusefs.StableAttr{Mode: syscall.S_IFREG}), h, fuse.FOPEN_DIRECT_IO, 0
}

func (n *node) Setattr(ctx context.Context, h fusefs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	handle, ok := h.(*uploadHandle)
	if !ok || handle.view != n.view || handle.rel != n.rel {
		return syscall.EROFS
	}
	// The copy client can set the size and timestamps of its new file.
	safe := *in
	safe.Valid &^= fuse.FATTR_UID | fuse.FATTR_GID | fuse.FATTR_MODE
	return handle.Setattr(ctx, &safe, out)
}

func (n *node) Mkdir(ctx context.Context, name string, _ uint32, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	if !n.view.current() {
		return nil, syscall.ESTALE
	}
	if !n.view.uploads {
		return nil, syscall.EROFS
	}
	if !validUploadName(name) {
		return nil, syscall.EINVAL
	}
	n.view.writes.Lock()
	defer n.view.writes.Unlock()
	root, err := os.OpenRoot(n.view.Root)
	if err != nil {
		return nil, fusefs.ToErrno(err)
	}
	defer root.Close()
	rel := path.Join(n.rel, name)
	if n.view.imports[strings.ToLower(rel)] {
		return nil, syscall.EEXIST
	}
	if err = n.view.checkDestination(ctx, root, n.rel, []string{name}); err != nil {
		return nil, fusefs.ToErrno(err)
	}
	if err := root.Mkdir(rel, 0755); err != nil {
		return nil, fusefs.ToErrno(err)
	}
	fi, err := root.Lstat(rel)
	if err != nil {
		return nil, fusefs.ToErrno(err)
	}
	n.view.invalidate(n.rel)
	child := &node{view: n.view, rel: rel, item: file{source: fi, name: name}}
	child.attributes(&out.Attr)
	return n.NewInode(ctx, child, fusefs.StableAttr{Mode: syscall.S_IFDIR}), 0
}

func (v *View) checkDestination(ctx context.Context, root *os.Root, dir string, names []string) error {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return err
	}
	reserved := make(map[string]bool, len(names))
	for _, name := range names {
		key := strings.ToLower(name)
		if reserved[key] {
			return fs.ErrInvalid
		}
		reserved[key] = true
	}
	for _, entry := range entries {
		if reserved[strings.ToLower(entry.Name())] {
			return fs.ErrExist
		}
	}
	v.mu.Lock()
	previous := v.dirs[dir]
	v.mu.Unlock()
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.EqualFold(path.Ext(entry.Name()), ".tpak") {
			rel := path.Join(dir, entry.Name())
			var cached *taterpak.Archive
			if previous != nil {
				cached = previous.packed[rel]
			}
			a, err := taterpak.RefreshInRoot(ctx, root, rel, cached)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			for _, m := range a.Members {
				if reserved[strings.ToLower(m.Name)] {
					return fs.ErrExist
				}
			}
		}
	}
	return nil
}
