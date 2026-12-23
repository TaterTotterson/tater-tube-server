package taterpak

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// Publish creates a new name without replacing an existing file. Shares that
// cannot link files must support exclusive creation. Never emulate it with a
// stat followed by a replacing rename. Keep the source until the caller commits.
func Publish(ctx context.Context, root *os.Root, from, to string) (fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, err := root.Lstat(from)
	if err != nil {
		return nil, err
	}
	if !src.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	err = root.Link(from, to)
	if err == nil {
		return src, nil
	}
	if !errors.Is(err, syscall.ENOTSUP) && !errors.Is(err, syscall.EOPNOTSUPP) && !errors.Is(err, syscall.ENOSYS) {
		return nil, err
	}
	return copyExclusive(ctx, root, from, to, src)
}

func copyExclusive(ctx context.Context, root *os.Root, from, to string, src fs.FileInfo) (fs.FileInfo, error) {
	in, err := root.Open(from)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	before, err := in.Stat()
	// On SMB the directory entry can show the create time until the
	// first reopen after a write. Compare timestamps on the open handle.
	if err != nil || !os.SameFile(src, before) || src.Size() != before.Size() {
		return nil, errors.New("source changed before copying")
	}
	out, err := root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, src.Mode().Perm()&0666)
	if err != nil {
		return nil, err
	}
	created, err := out.Stat()
	if err != nil {
		out.Close()
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			if current, e := root.Lstat(to); e == nil && os.SameFile(created, current) {
				_ = root.Remove(to)
			}
		}
	}()

	want := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, want), interruptible{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	closed := out.Close()
	if err != nil {
		return nil, err
	}
	if closed != nil {
		return nil, closed
	}
	after, err := in.Stat()
	if err != nil || n != before.Size() || !sameVersion(before, after) {
		return nil, errors.New("source changed while copying")
	}

	// Reopen after close. SMB can finalize file attributes on the last close.
	check, err := root.Open(to)
	if err != nil {
		return nil, err
	}
	defer check.Close()
	got := sha256.New()
	count, err := io.Copy(got, interruptible{ctx, check})
	if err != nil {
		return nil, err
	}
	saved, err := check.Stat()
	if err != nil || !os.SameFile(created, saved) || count != n || saved.Size() != n || !bytes.Equal(want.Sum(nil), got.Sum(nil)) {
		return nil, fmt.Errorf("could not verify the saved copy of %s", to)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	complete = true
	return saved, nil
}

func sameVersion(a, b fs.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
