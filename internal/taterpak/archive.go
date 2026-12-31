// Package taterpak supplies the same read-only archive view to HTTP and Samba.
package taterpak

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	DeleteOriginals bool   `json:"deleteOriginals,omitempty"`
	Disabled        bool   `json:"disabled,omitempty"`
	MemoryMiB       int    `json:"memoryMiB,omitempty"`
	DiskGiB         int    `json:"diskGiB,omitempty"`
	Directory       string `json:"directory,omitempty"`
	Mode            string `json:"mode,omitempty"`
	SwitchKeysPath  string `json:"-"`
}

func isSwitchSystem(system string) bool {
	return system == "switch" || system == "switch2"
}

func (o Options) PackingProfile(system string) (mode string, blockBytes int64) {
	if isSwitchSystem(system) || system == "3do" {
		return "fast", 32 << 20
	}
	return o.Defaults().Mode, blockSize
}

func (o Options) Defaults() Options {
	if o.MemoryMiB == 0 {
		o.MemoryMiB = 512
	}
	if o.DiskGiB == 0 {
		o.DiskGiB = 20
	}
	if o.Mode == "" {
		o.Mode = "32"
	}
	return o
}

func (o Options) Validate() error {
	o = o.Defaults()
	if o.MemoryMiB < 32 || o.MemoryMiB > 16384 || o.DiskGiB < 1 || o.DiskGiB > 4096 {
		return errors.New("choose 32–16384 MiB of memory and 1–4096 GiB of disk cache")
	}
	if o.Mode != "32" && o.Mode != "64" && o.Mode != "fast" {
		return errors.New("unknown TaterPak mode")
	}
	if o.Directory != "" && (!filepath.IsAbs(o.Directory) || filepath.Clean(o.Directory) == "/") {
		return errors.New("choose an absolute TaterPak cache folder")
	}
	return nil
}

type Member struct {
	Name              string
	OriginalExtension string
	ModifiedAt        int64
	Size              int64
	SHA256            string
	Mapped            bool
	Reconstruction    string
}
type Metadata struct {
	System, SystemName, Title, Region              string
	Year, Genre, Developer, Publisher, Description string
	NativeIDType, NativeID                         string
	ContentID, Writer                              string
	SourceBytes, PackedAt                          int64
}

type Archive struct {
	Root, Rel string
	Source    fs.FileInfo
	Members   []Member
	Metadata  Metadata
	Bytes     int64
	BlockSize int64
	key       string
}

func (a *Archive) Member(name string) (Member, bool) {
	for _, m := range a.Members {
		if m.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

func worker() (string, error) {
	bin := os.Getenv("TATERPAK_WORKER")
	if bin == "" {
		bin = "taterpak-worker"
		if executable, err := os.Executable(); err == nil {
			adjacent := filepath.Join(filepath.Dir(executable), bin)
			if name, err := exec.LookPath(adjacent); err == nil {
				return name, nil
			}
		}
	} else if !filepath.IsAbs(bin) {
		return "", fs.ErrInvalid
	}
	return exec.LookPath(bin)
}
func Available() bool { _, err := worker(); return err == nil }

// Bound CPU use across scans, simultaneous players, read-ahead and packing.
var slots = make(chan struct{}, 3)

func run(ctx context.Context, input io.Reader, output io.Writer, args ...string) error {
	return runWorker(ctx, input, output, nil, nil, args...)
}

// A range job reads its request from stdin and an already opened archive on fd 3.
func runWorker(ctx context.Context, input io.Reader, output io.Writer, archive *os.File, env []string, args ...string) error {
	exe, err := worker()
	if err != nil {
		return errors.New("TaterPak worker is unavailable")
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Stdin, cmd.Stdout = input, output
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	if archive != nil {
		cmd.ExtraFiles = []*os.File{archive}
	}
	var diag bytes.Buffer
	cmd.Stderr = &diag
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("TaterPak %s failed (%w) %.250s", args[0], err, strings.TrimSpace(diag.String()))
	}
	return nil
}

// Only pass a descriptor opened inside the configured library. Keep the
// original file identity, size and timestamp for each future open.
func Inspect(ctx context.Context, root, rel string) (*Archive, error) {
	return Refresh(ctx, root, rel, nil)
}

// Reuse an immutable index on repeated directory listings and automatic scans.
func Refresh(ctx context.Context, root, rel string, previous *Archive) (*Archive, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	return RefreshInRoot(ctx, directory, rel, previous)
}

// RefreshInRoot lets callers check an entire directory with one root handle.
func RefreshInRoot(ctx context.Context, root *os.Root, rel string, previous *Archive) (*Archive, error) {
	if previous != nil && previous.Root == root.Name() && previous.Rel == rel {
		fi, err := root.Stat(rel)
		if err != nil {
			return nil, err
		}
		if !fi.Mode().IsRegular() {
			return nil, fs.ErrInvalid
		}
		if previous.matches(fi) {
			return previous, nil
		}
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	a := &Archive{Root: root.Name(), Rel: rel, Source: fi}
	var out bytes.Buffer
	if err = run(ctx, f, &out, "info"); err != nil {
		return nil, err
	}
	var index struct {
		Members   []Member
		Metadata  Metadata
		BlockSize int64
	}
	if json.Unmarshal(out.Bytes(), &index) != nil || len(index.Members) < 1 || len(index.Members) > 2 || len(index.Metadata.ContentID) != 64 {
		return nil, fs.ErrInvalid
	}
	if index.BlockSize == 0 {
		index.BlockSize = blockSize // Workers predating variable blocks omit this field.
	}
	if index.BlockSize < blockSize || index.BlockSize > 64<<20 || index.BlockSize&(index.BlockSize-1) != 0 {
		return nil, fs.ErrInvalid
	}
	a.BlockSize = index.BlockSize
	a.Members, a.Metadata = index.Members, index.Metadata
	for _, m := range a.Members {
		if !fs.ValidPath(m.Name) || path.Base(m.Name) != m.Name || strings.HasPrefix(m.Name, ".") ||
			strings.EqualFold(path.Ext(m.Name), ".tpak") || m.Size < 0 || len(m.SHA256) != 64 {
			return nil, fs.ErrInvalid
		}
		a.Bytes += m.Size
	}
	a.key = fmt.Sprintf("%s\x00%s\x00%d:%d:%x", a.Root, rel, fi.Size(), fi.ModTime().UnixNano(), sha256.Sum256(out.Bytes()))
	return a, nil
}

func (a *Archive) matches(fi fs.FileInfo) bool {
	return os.SameFile(a.Source, fi) && a.Source.ModTime().Equal(fi.ModTime()) && fi.Size() == a.Source.Size()
}

func (a *Archive) open() (*os.File, error) {
	f, err := os.OpenInRoot(a.Root, a.Rel)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || !a.matches(fi) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

// OpenArchive pins the same file identity as the inspected index.
func (a *Archive) OpenArchive() (*os.File, error) { return a.open() }

// Verify the published file independently of the playback cache before a
// library operation can retire a source or discard a backup.
func (a *Archive) Verify(ctx context.Context) error {
	f, err := a.open()
	if err != nil {
		return err
	}
	defer f.Close()
	return run(ctx, f, nil, "verify", strconv.FormatInt(a.Bytes, 10))
}

func (a *Archive) RestoreTo(ctx context.Context, directory string) error {
	f, err := a.open()
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = a.load(ctx, f, directory)
	return err
}

// Full restores always verify the decoded member digests against the snapshot
// as well as the worker's checks against the currently opened archive.
func (a *Archive) load(ctx context.Context, f *os.File, directory string) ([]byte, error) {
	size := strconv.FormatInt(a.Bytes, 10)
	if directory != "" {
		if err := run(ctx, f, nil, "restore", size, directory); err != nil {
			return nil, err
		}
	} else {
		out := bytes.NewBuffer(make([]byte, 0, a.Bytes))
		if err := run(ctx, f, out, "load", size); err != nil {
			return nil, err
		}
		if int64(out.Len()) != a.Bytes {
			return nil, io.ErrUnexpectedEOF
		}
		data := out.Bytes()
		var offset int64
		for _, m := range a.Members {
			if fmt.Sprintf("%x", sha256.Sum256(data[offset:offset+m.Size])) != m.SHA256 {
				return nil, fs.ErrInvalid
			}
			offset += m.Size
		}
		return data, nil
	}
	for _, m := range a.Members {
		file, err := os.OpenInRoot(directory, m.Name)
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		n, err := io.Copy(hash, file)
		file.Close()
		if err != nil || n != m.Size || fmt.Sprintf("%x", hash.Sum(nil)) != m.SHA256 {
			return nil, fs.ErrInvalid
		}
	}
	return nil, nil
}
