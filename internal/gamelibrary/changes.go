package gamelibrary

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"sync"
	"syscall"
	"time"
)

// Directory listings live only in memory. Startup always establishes a fresh
// baseline, even when a saved catalog is already serving players.
type directory struct {
	modified       time.Time
	entries        []fs.DirEntry
	info           map[string]fs.FileInfo
	metadata       map[string]metadata
	packages       map[string]xboxPackage
	xboxExecutable bool
}

type inventory map[string]*directory

type libraryFS struct {
	scanFS
	root        *os.Root
	reuse, next inventory
}

func (s libraryFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if old := s.reuse[name]; old != nil {
		s.next[name] = old
		return old.entries, nil
	}
	// Record the stamp before enumerating. A concurrent addition will
	// invalidate the listing on the next check, even if this read missed it.
	fi, err := s.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fs.ErrInvalid
	}
	entries, err := s.scanFS.ReadDir(name)
	if err == nil {
		s.next[name] = &directory{modified: fi.ModTime(), entries: entries, info: map[string]fs.FileInfo{}}
	}
	return entries, err
}

// Probe only folders that the last walk actually entered, including empty
// and nested folders. A bounded number of concurrent stats hides SMB latency.
// Checkpoints run on the dispatching goroutine, just like the full scanner.
func (idx *Index) unchanged(ctx context.Context, checkpoint func() error) (inventory, error) {
	root, err := os.OpenRoot(idx.Settings.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	keep := maps.Clone(idx.dirs)
	for dir := range idx.recheck {
		delete(keep, dir)
	}
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	names := make(chan string)
	probeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	for range min(6, len(idx.dirs)) {
		wg.Go(func() {
			for name := range names {
				fi, err := root.Lstat(name)
				if err == nil && fi.IsDir() && fi.ModTime().Equal(idx.dirs[name].modified) {
					continue
				}
				mu.Lock()
				if name != "." && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || (err == nil && !fi.IsDir())) {
					// Re-read the parent even on shares with coarse timestamps.
					delete(keep, path.Dir(name))
				} else if err != nil && firstErr == nil {
					firstErr = err
					cancel()
				}
				delete(keep, name)
				mu.Unlock()
			}
		})
	}
send:
	for name := range idx.dirs {
		if err = checkpoint(); err != nil {
			break
		}
		select {
		case names <- name:
		case <-probeCtx.Done():
			break send
		}
	}
	close(names)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return keep, ctx.Err()
}

// A nil index and nil error mean that nothing changed. In particular, don't
// rewrite the disk catalog, revisit artwork, or advance TaterPak observations.
func checkChanges(ctx context.Context, previous *Index, checkpoint func() error) (*Index, error) {
	if err := checkpoint(); err != nil {
		return nil, err
	}
	keep, err := previous.unchanged(ctx, checkpoint)
	if err != nil {
		return nil, err
	}
	if len(keep) == len(previous.dirs) {
		return nil, nil
	}
	return scanTree(ctx, previous.Settings, checkpoint, previous, keep)
}
