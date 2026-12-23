package taterpak

import (
	"context"
	"io"
	"os"
	"sync"
)

// DeferredMember pins the archive on open. Metadata-only callers can close
// it without reserving cache space or running the decoder.
type DeferredMember struct {
	mu      sync.Mutex
	size    int64
	source  *os.File
	reader  ReadHandle
	prepare func(context.Context, *os.File) (ReadHandle, error)
}

func (s *Store) OpenDeferred(a *Archive, name string) (*DeferredMember, error) {
	o := s.Options()
	m, f, err := openMemberSource(a, name, o)
	if err != nil {
		return nil, err
	}
	return &DeferredMember{
		size: m.Size, source: f,
		prepare: func(ctx context.Context, f *os.File) (ReadHandle, error) {
			info, err := f.Stat()
			if err != nil {
				return nil, err
			}
			if !a.matches(info) {
				return nil, os.ErrNotExist
			}
			// The worker may have advanced the position on a canceled read.
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return nil, err
			}
			return s.prepareMember(ctx, a, m, f, true, o)
		},
	}, nil
}

func (h *DeferredMember) ReadAt(ctx context.Context, dst []byte, off int64) (int, error) {
	if off < 0 {
		return 0, os.ErrInvalid
	}
	if len(dst) == 0 {
		return 0, nil
	}
	if off >= h.size {
		return 0, io.EOF
	}
	h.mu.Lock()
	reader := h.reader
	if reader == nil {
		if h.source == nil {
			h.mu.Unlock()
			return 0, os.ErrClosed
		}
		var err error
		reader, err = h.prepare(ctx, h.source)
		if err != nil {
			h.mu.Unlock()
			return 0, err
		}
		h.reader, h.source = reader, nil
	}
	h.mu.Unlock()
	return reader.ReadAt(dst, off)
}

func (h *DeferredMember) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.source != nil {
		source := h.source
		h.source = nil
		return source.Close()
	}
	if h.reader != nil {
		reader := h.reader
		h.reader = nil
		return reader.Close()
	}
	return nil
}
