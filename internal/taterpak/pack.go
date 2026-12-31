package taterpak

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
	"github.com/google/uuid"
)

// Copy from pinned descriptors into private staging. No writable source mount
// or filename supplied by a web client is needed. Publish verified archives
// without overwriting anything in the destination filesystem.
func Pack(ctx context.Context, root string, files []string, out *os.Root, options Options) (int64, int64, error) {
	return PackWithMetadata(ctx, root, files, out, options, Metadata{})
}

func PackWithMetadata(ctx context.Context, root string, files []string, out *os.Root, options Options, meta Metadata) (int64, int64, error) {
	return PackWithProgress(ctx, root, files, out, options, meta, nil)
}

func PackWithProgress(ctx context.Context, root string, files []string, out *os.Root, options Options, meta Metadata, report PackReporter) (int64, int64, error) {
	return pack(ctx, root, files, out, options, meta, "", report)
}

// PackCHD stores verified disc files in a standard TPAK and returns the
// original CHD size alongside the archive size.
func PackCHD(ctx context.Context, root, file, format string, out *os.Root, options Options, meta Metadata, report PackReporter) (int64, int64, error) {
	if !strings.EqualFold(path.Ext(file), ".chd") || (format != "cue" && format != "iso") {
		return 0, 0, fs.ErrInvalid
	}
	return pack(ctx, root, []string{file}, out, options, meta, format, report)
}

func pack(ctx context.Context, root string, files []string, out *os.Root, options Options, meta Metadata,
	chdFormat string, report PackReporter) (int64, int64, error) {
	if len(files) < 1 {
		return 0, 0, fs.ErrInvalid
	}
	cci := (meta.System == "" || meta.System == "xbox") && strings.EqualFold(path.Ext(files[0]), ".cci")
	if len(files) > 2 && (!cci || len(files) > xboxdisc.MaxCCIParts) {
		return 0, 0, fs.ErrInvalid
	}
	var keys string
	var env []string
	system := meta.System
	if slices.ContainsFunc(files, IsSwitchPackage) {
		system = "switch"
		var err error
		keys, err = ResolveSwitchKeys(options.SwitchKeysPath)
		if err != nil {
			return 0, 0, err
		}
		env = []string{"TATERPAK_SWITCH_KEYS=" + keys}
	} else if strings.EqualFold(path.Ext(files[0]), ".nup") {
		system = "switch2"
	}
	stem := strings.TrimSuffix(files[0], path.Ext(files[0]))
	if cci {
		stem, _ = xboxdisc.CCIName(files[0])
	}
	target := stem + ".tpak"
	if !fs.ValidPath(target) {
		return 0, 0, fs.ErrInvalid
	}
	if _, err := out.Lstat(target); err == nil {
		return 0, 0, fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return 0, 0, err
	}
	work, err := os.MkdirTemp(options.Directory, ".taterpack-")
	if err != nil {
		return 0, 0, err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "source")
	dst := filepath.Join(work, "output")
	if err = os.Mkdir(src, 0700); err != nil {
		return 0, 0, err
	}
	var original int64
	for _, rel := range files {
		if !fs.ValidPath(rel) || path.Dir(rel) != path.Dir(files[0]) || strings.EqualFold(path.Ext(rel), ".tpak") {
			return 0, 0, fs.ErrInvalid
		}
		f, err := os.OpenInRoot(root, rel)
		if err != nil {
			return 0, 0, err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 128<<30 {
			return 0, 0, fs.ErrInvalid
		}
		stagedPath := filepath.Join(src, path.Base(rel))
		if chdFormat != "" {
			stagedPath = filepath.Join(work, "input.chd")
		}
		staged, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return 0, 0, err
		}
		n, err := io.Copy(staged, interruptible{ctx, f})
		closed := staged.Close()
		after, statErr := f.Stat()
		if err != nil {
			return 0, 0, err
		}
		if closed != nil {
			return 0, 0, closed
		}
		if statErr != nil || n != fi.Size() || n != after.Size() || !after.ModTime().Equal(fi.ModTime()) {
			return 0, 0, errors.New("source changed while copying")
		}
		// The worker sees only staged inputs. Preserve the source dates.
		if err = os.Chtimes(staged.Name(), fi.ModTime(), fi.ModTime()); err != nil {
			return 0, 0, err
		}
		original += n
		if chdFormat != "" {
			if err := extractCHD(ctx, stagedPath, src, path.Base(rel), chdFormat); err != nil {
				return 0, 0, err
			}
			entries, err := os.ReadDir(src)
			if err != nil {
				return 0, 0, err
			}
			for _, entry := range entries {
				if err := os.Chtimes(filepath.Join(src, entry.Name()), fi.ModTime(), fi.ModTime()); err != nil {
					return 0, 0, err
				}
			}
		}
	}
	// Go's CPU budget accounts for Linux CPU affinity and container quotas.
	env = append(env, "TATERPAK_PACK_THREADS="+strconv.Itoa(min(runtime.GOMAXPROCS(0), 32)), "TMPDIR="+work)
	var progress io.Writer
	if report != nil {
		env = append(env, "TATERPAK_PACK_PROGRESS=1")
		progress = &packProgressOutput{report: report}
	}
	mode, blockBytes := options.PackingProfile(system)
	args := []string{"pack", mode, src, dst, meta.System, meta.SystemName, meta.Title, meta.Region,
		meta.Year, meta.Genre, meta.Developer, meta.Publisher, meta.Description,
		meta.NativeIDType, meta.NativeID}
	if blockBytes != blockSize {
		args = append(args, strconv.FormatInt(blockBytes, 10))
	}
	if err = runWorker(ctx, nil, progress, nil, env, args...); err != nil {
		if keys != "" && ctx.Err() == nil {
			if _, keyErr := ResolveSwitchKeys(keys); keyErr != nil {
				return 0, 0, keyErr
			}
		}
		return 0, 0, err
	}
	verified, err := os.Open(filepath.Join(dst, path.Base(target)))
	if err != nil {
		return 0, 0, err
	}
	defer verified.Close()
	report.Phase("saving")
	if err = out.MkdirAll(path.Dir(target), 0755); err != nil {
		return 0, 0, err
	}
	tmp := path.Join(path.Dir(target), ".pending-"+uuid.NewString())
	pending, err := out.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return 0, 0, err
	}
	defer out.Remove(tmp)
	size, err := io.Copy(pending, interruptible{ctx, verified})
	if err == nil {
		err = pending.Sync()
	}
	closed := pending.Close()
	if err != nil {
		return 0, 0, err
	}
	if closed != nil {
		return 0, 0, closed
	}
	if err = ctx.Err(); err != nil {
		return 0, 0, err
	}
	if _, err = Publish(ctx, out, tmp, target); err != nil {
		return 0, 0, err
	}
	return original, size, nil
}

type interruptible struct {
	ctx  context.Context
	file *os.File
}

func (r interruptible) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(b)
}
