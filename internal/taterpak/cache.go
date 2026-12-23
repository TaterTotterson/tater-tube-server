package taterpak

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// Cache entries are immutable once ready. Pins protect active files against
// eviction. Reservations include in-flight work, including duplicate opens.
type Store struct {
	mu      sync.Mutex
	options Options
	entries map[string]*entry
	used    [2]int64
	closed  bool
}

type entry struct {
	ready  chan struct{}
	refs   int
	last   time.Time
	tier   int
	charge int64
	err    error
	data   []byte
	dir    string
}

type Stats struct {
	Memory  int64 `json:"memory"`
	Disk    int64 `json:"disk"`
	Entries int   `json:"entries"`
}

func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{s.used[0], s.used[1], len(s.entries)}
}
func (s *Store) Configure(o Options) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.options = o.Defaults()
	s.trim(0, 0)
	s.trim(1, 0)
}
func (s *Store) Options() Options {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.options.Defaults()
}

func (s *Store) remove(k string, e *entry) {
	if e.dir != "" {
		_ = os.RemoveAll(e.dir)
	} // Only our private random directory.
	delete(s.entries, k)
	s.used[e.tier] -= e.charge
}

func (s *Store) trim(tier int, need int64) bool {
	o := s.options.Defaults()
	limit := int64(o.MemoryMiB) << 20
	if tier == 1 {
		limit = int64(o.DiskGiB) << 30
	}
	if need > limit {
		return false
	}
	for s.used[tier]+need > limit {
		var oldest *entry
		var key string
		for k, e := range s.entries {
			if e.tier == tier && e.refs == 0 && (oldest == nil || e.last.Before(oldest.last)) {
				oldest, key = e, k
			}
		}
		if oldest == nil {
			return false
		}
		s.remove(key, oldest)
	}
	return true
}

func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for k, e := range s.entries {
		if e.refs == 0 {
			s.remove(k, e)
		}
	}
}

func (s *Store) acquire(ctx context.Context, key string, tier int, charge int64, fill func(*entry) error) (*entry, func(), error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, nil, os.ErrClosed
	}
	if s.entries == nil {
		s.entries = make(map[string]*entry)
	}
	e := s.entries[key]
	fresh := e == nil
	if fresh {
		charge = max(charge, 4096)
		if !s.trim(tier, charge) {
			s.mu.Unlock()
			return nil, nil, errors.New("TaterPak cache is full or the game exceeds its limit")
		}
		e = &entry{ready: make(chan struct{}), tier: tier, charge: charge}
		s.entries[key] = e
		s.used[tier] += charge
	}
	e.refs++
	s.mu.Unlock()
	release := sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		e.last = time.Now()
		e.refs--
		if e.refs == 0 {
			if s.closed || e.err != nil {
				s.remove(key, e)
			} else {
				s.trim(tier, 0)
			}
		}
	})
	if fresh {
		e.err = fill(e)
		close(e.ready)
	} else {
		select {
		case <-e.ready:
		case <-ctx.Done():
			release()
			return nil, nil, ctx.Err()
		}
	}
	if e.err != nil {
		release()
		return nil, nil, e.err
	}
	return e, release, nil
}

type ReadHandle interface {
	io.Reader
	io.ReaderAt
	io.Closer
}
type handle struct {
	io.Reader
	io.ReaderAt
	close func()
}

func (h *handle) Close() error { h.close(); return nil }

// HTTP requests require fully verified files. SMB can seek through a direct
// disc image after validating the compressed stream and its block references.
func (s *Store) Open(ctx context.Context, a *Archive, name string, seek bool) (ReadHandle, error) {
	o := s.Options()
	m, f, err := openMemberSource(a, name, o)
	if err != nil {
		return nil, err
	}
	h, err := s.prepareMember(ctx, a, m, f, seek, o)
	if err != nil {
		f.Close()
	}
	return h, err
}

func openMemberSource(a *Archive, name string, o Options) (Member, *os.File, error) {
	if o.Disabled {
		return Member{}, nil, os.ErrNotExist
	}
	m, ok := a.Member(name)
	if !ok {
		return Member{}, nil, os.ErrNotExist
	}
	f, err := a.open()
	return m, f, err
}

// prepareMember consumes f on success. On failure the caller still owns it.
func (s *Store) prepareMember(ctx context.Context, a *Archive, m Member, f *os.File, seek bool, o Options) (ReadHandle, error) {
	if (seek || isSwitchSystem(a.Metadata.System)) && len(a.Members) == 1 &&
		(!m.Mapped || m.Reconstruction == "switch") && a.Bytes > min(64<<20, int64(o.MemoryMiB)<<20) {
		references, mapLimit, window := a.rangeLayout()
		if max(4096, references+mapLimit)+max(4096, window) <= int64(o.MemoryMiB)<<20 {
			return s.random(ctx, a, f)
		}
	}
	tier := 0
	key := "ram:" + a.key
	if a.Bytes > min(64<<20, int64(o.MemoryMiB)<<20) {
		tier = 1
		key = "disk:" + o.Directory + "\x00" + a.key
	}
	e, release, err := s.acquire(ctx, key, tier, a.Bytes, func(e *entry) error {
		if tier == 1 {
			if o.Directory != "" {
				if err := os.MkdirAll(o.Directory, 0700); err != nil {
					return err
				}
			}
			dir, err := os.MkdirTemp(o.Directory, ".taterpak-")
			if err != nil {
				return err
			}
			e.dir = dir
		}
		data, err := a.load(ctx, f, e.dir)
		e.data = data
		return err
	})
	if err != nil {
		return nil, err
	}
	if e.dir != "" {
		file, err := os.OpenInRoot(e.dir, m.Name)
		if err != nil {
			release()
			return nil, err
		}
		f.Close()
		return &handle{file, file, sync.OnceFunc(func() { file.Close(); release() })}, nil
	}
	var start int64
	for _, part := range a.Members {
		if part.Name == m.Name {
			break
		}
		start += part.Size
	}
	r := bytes.NewReader(e.data[start : start+m.Size])
	f.Close()
	return &handle{r, r, release}, nil
}
