package taterpak

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"io"
	"io/fs"
	"os"
	"strconv"
)

type downloadStream struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (r *downloadStream) Close() error {
	r.cancel()
	return r.PipeReader.Close()
}

// OpenStream streams playable bytes without materializing a restored file.
// It pins the scanned archive and shares its validated block plan across
// downloads of different members of the same game.
func (s *Store) OpenStream(ctx context.Context, a *Archive, name string) (io.ReadCloser, error) {
	m, f, err := openMemberSource(a, name, s.Options())
	if err != nil {
		return nil, err
	}
	var reader *blockReader
	var refs []byte
	var release func()
	if m.Reconstruction == "switch" {
		reader, release, err = s.blockSource(ctx, a, f)
	} else {
		refs, release, err = s.streamPlan(ctx, a, m, f)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	r, w := io.Pipe()
	go func() {
		defer f.Close()
		defer release()
		defer cancel()
		out := &verifiedOutput{dest: w, remaining: m.Size, sum: sha256.New()}
		var err error
		if reader != nil {
			err = streamWindows(ctx, reader, out)
		} else {
			err = runWorker(ctx, bytes.NewReader(refs), out, f, nil,
				"stream-member", m.Name, m.SHA256, strconv.FormatInt(m.Size, 10))
		}
		if err == nil {
			err = out.finish(m)
		}
		w.CloseWithError(err)
	}()
	return &downloadStream{r, cancel}, nil
}

func streamWindows(ctx context.Context, reader *blockReader, out io.Writer) error {
	for start := int64(0); start < reader.size; start += reader.window {
		b, err := reader.decodeWindow(ctx, start, min(reader.window, reader.size-start))
		if err != nil {
			return err
		}
		if _, err := out.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) streamPlan(ctx context.Context, a *Archive, selected Member, f *os.File) ([]byte, func(), error) {
	header := len(a.Members) * 4
	maxPlan := int64(header)
	for _, member := range a.Members {
		maxPlan += (member.Size + a.BlockSize - 1) / a.BlockSize * referenceSize
	}
	e, release, err := s.acquire(ctx, "stream-plan:"+a.key, 0, maxPlan, func(e *entry) error {
		var refs bytes.Buffer
		if err := run(ctx, f, &refs, "plan-stream"); err != nil {
			return err
		}
		if refs.Len() < header || int64(refs.Len()) > maxPlan {
			return fs.ErrInvalid
		}
		e.data = refs.Bytes()
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	plan := e.data[header:]
	var refs []byte
	for i, member := range a.Members {
		count := int64(binary.LittleEndian.Uint32(e.data[i*4:]))
		n := count * referenceSize
		if n > int64(len(plan)) || count > (member.Size+a.BlockSize-1)/a.BlockSize {
			release()
			return nil, nil, fs.ErrInvalid
		}
		if member.Name == selected.Name {
			refs = plan[:n]
		}
		plan = plan[n:]
	}
	if refs == nil || len(plan) != 0 {
		release()
		return nil, nil, fs.ErrInvalid
	}
	return refs, release, nil
}

// Withhold the final byte until the decoder exits successfully and the full
// hash matches. A fixed-length downloader must see a short body on any failure.
type verifiedOutput struct {
	dest      io.Writer
	remaining int64
	sum       hash.Hash
	last      byte
}

func (w *verifiedOutput) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	length := int64(len(p))
	if length > w.remaining {
		return 0, fs.ErrInvalid
	}
	send := p
	if length == w.remaining {
		w.last = p[len(p)-1]
		send = p[:len(p)-1]
	}
	if len(send) != 0 {
		n, err := w.dest.Write(send)
		if err != nil {
			return n, err
		}
		if n != len(send) {
			return n, io.ErrShortWrite
		}
	}
	w.remaining -= length
	w.sum.Write(p)
	return len(p), nil
}

func (w *verifiedOutput) finish(member Member) error {
	if w.remaining != 0 {
		return io.ErrUnexpectedEOF
	}
	if hex.EncodeToString(w.sum.Sum(nil)) != member.SHA256 {
		return fs.ErrInvalid
	}
	if member.Size > 0 {
		_, err := w.dest.Write([]byte{w.last})
		return err
	}
	return nil
}
