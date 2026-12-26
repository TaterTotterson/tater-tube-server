package taterpak

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"sync"
	"time"
)

const blockSize = 512 << 10
const referenceSize = 8 + 4 + sha256.Size

type blockReader struct {
	store    *Store
	file     *os.File
	key      string
	size     int64
	block    int64
	window   int64
	plan     []byte
	sections []switchSection
}

func (a *Archive) rangeLayout() (references, mapLimit, window int64) {
	references = ((a.Bytes + a.BlockSize - 1) / a.BlockSize) * referenceSize
	window = a.BlockSize
	if a.BlockSize == blockSize {
		window = 4 * blockSize
	}
	if a.Members[0].Reconstruction == "switch" {
		mapLimit = 4 << 20 // Bound from the archive parser.
		if a.BlockSize == blockSize {
			window = 8 * blockSize
		}
	}
	return references, mapLimit, min(window, a.Bytes)
}

func (s *Store) random(ctx context.Context, a *Archive, f *os.File) (ReadHandle, error) {
	r, release, err := s.blockSource(ctx, a, f)
	if err != nil {
		return nil, err
	}
	section := io.NewSectionReader(r, 0, a.Bytes)
	return &handle{section, section, sync.OnceFunc(func() { f.Close(); release() })}, nil
}

func (s *Store) blockSource(ctx context.Context, a *Archive, f *os.File) (*blockReader, func(), error) {
	size, mapLimit, window := a.rangeLayout()
	switchPlain := mapLimit > 0
	charge := size + mapLimit
	e, release, err := s.acquire(ctx, "plan:"+a.key, 0, charge, func(e *entry) error {
		var buf bytes.Buffer
		args := []string{"plan"}
		if switchPlain {
			args[0] = "plan-switch"
		}
		if isSwitchSystem(a.Metadata.System) || switchPlain {
			// Direct packages verify their full decoded hash. Reconstructed
			// packages verify the payload and each requested encoded record.
			args = append(args, a.Members[0].SHA256)
		}
		if err := run(ctx, f, &buf, args...); err != nil {
			return err
		}
		if (!switchPlain && int64(buf.Len()) != size) ||
			(switchPlain && (int64(buf.Len()) < size+72 || int64(buf.Len()) > charge)) {
			return fs.ErrInvalid
		}
		e.data = buf.Bytes()
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	var sections []switchSection
	if switchPlain {
		sections, err = parseSwitchSections(e.data[size:], a.Bytes)
		if err != nil {
			release()
			return nil, nil, err
		}
	}
	return &blockReader{store: s, file: f, key: a.key, size: a.Bytes, block: a.BlockSize,
		window: window, plan: e.data[:size], sections: sections}, release, nil
}

func (r *blockReader) ReadAt(dst []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	n := 0
	for n < len(dst) {
		if off >= r.size {
			return n, io.EOF
		}
		start := off / r.window * r.window
		length := min(r.window, r.size-start)
		key := fmt.Sprintf("block:%d:%s", start, r.key)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		e, release, err := r.store.acquire(ctx, key, 0, length, func(e *entry) error {
			data, err := r.decodeWindow(ctx, start, length)
			e.data = data
			return err
		})
		cancel()
		if err != nil {
			return n, err
		}
		copied := copy(dst[n:], e.data[off-start:])
		release()
		off += int64(copied)
		n += copied
	}
	return n, nil
}

func (r *blockReader) decodeWindow(ctx context.Context, start, length int64) ([]byte, error) {
	first := (start / r.block) * referenceSize
	references := r.plan[first : first+((length+r.block-1)/r.block)*referenceSize]
	output := bytes.NewBuffer(make([]byte, 0, length))
	args := []string{"read-direct", strconv.FormatInt(length, 10)}
	if r.block != blockSize {
		args = append(args, strconv.FormatInt(r.block, 10))
	}
	if err := runWorker(ctx, bytes.NewReader(references), output, r.file, nil, args...); err != nil {
		return nil, err
	}
	if int64(output.Len()) != length {
		return nil, io.ErrUnexpectedEOF
	}
	if len(r.sections) != 0 {
		if err := encryptSwitchWindow(output.Bytes(), start, r.sections); err != nil {
			return nil, err
		}
	}
	return output.Bytes(), nil
}
