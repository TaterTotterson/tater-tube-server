package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"
	"sync"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
	"github.com/gofiber/fiber/v2"
	"golang.org/x/sync/singleflight"
)

type xboxInstallCache struct {
	mu      sync.Mutex
	layouts map[string]*xboxdisc.Layout
	parse   singleflight.Group
}

func (x *xboxInstallCache) layout(key string, source io.ReaderAt, size int64) (*xboxdisc.Layout, error) {
	x.mu.Lock()
	cached := x.layouts[key]
	x.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	result, err, _ := x.parse.Do(key, func() (any, error) {
		layout, err := xboxdisc.Parse(source, size)
		if err != nil {
			return nil, err
		}
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.layouts == nil || len(x.layouts) >= 4 {
			x.layouts = make(map[string]*xboxdisc.Layout)
		}
		x.layouts[key] = layout
		return layout, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*xboxdisc.Layout), nil
}

func (s *Server) openXboxInstall(c *fiber.Ctx, version string) (taterpak.ReadHandle, *xboxdisc.Layout, error) {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	file, ok := idx.XboxDisc(c.Params("id"))
	if !ok {
		return nil, nil, RespondError(c, 404, "XBOX_DISC", "This Xbox disc is unavailable", "")
	}
	if version != "" && version != file.Version {
		return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Install it again.", "")
	}
	// Use the verified Game Library download, including packed image members.
	source, opened, err := idx.Download(c.UserContext(), file.ID, &s.games.Paks)
	if err != nil {
		return nil, nil, RespondServiceUnavailable(c, "Cannot open the Xbox disc", "Check the file and TaterPak cache on the server")
	}
	if opened.Version != file.Version || opened.Size != file.Size {
		source.Close()
		return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Refresh Game Center.", "")
	}
	key := idx.Settings.Root + "\x00" + file.ID + "\x00" + file.Version
	layout, err := s.xboxInstalls.layout(key, source, file.Size)
	if err != nil {
		source.Close()
		if errors.Is(err, xboxdisc.ErrUnsupported) {
			return nil, nil, RespondError(c, 422, "XBOX_DISC_FORMAT", "This disc cannot be installed on FATX", err.Error())
		}
		return nil, nil, RespondServiceUnavailable(c, "Cannot read the Xbox disc", "")
	}
	c.Set("X-Game-Version", file.Version)
	c.Type("bin")
	return source, layout, nil
}

func (s *Server) handleXboxInstallManifest(c *fiber.Ctx) error {
	source, layout, err := s.openXboxInstall(c, "")
	if source == nil {
		return err
	}
	defer source.Close()
	return c.Send(layout.Manifest())
}

func (s *Server) handleXboxInstallData(c *fiber.Ctx) error {
	return s.sendXboxInstallData(c, false)
}

func (s *Server) handleXboxInstallStream(c *fiber.Ctx) error {
	return s.sendXboxInstallData(c, true)
}

func (s *Server) sendXboxInstallData(c *fiber.Ctx, stream bool) error {
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	version := c.Query("version")
	if err != nil || offset < 0 || version == "" {
		return RespondValidationError(c, "An Xbox download offset and version are required", "")
	}
	source, layout, err := s.openXboxInstall(c, version)
	if source == nil {
		return err
	}
	if offset >= layout.Size() {
		source.Close()
		return RespondError(c, 416, "XBOX_DISC_RANGE", "The offset is outside the install", "")
	}
	if stream {
		c.Set("X-Tater-Output", "xbox-install-v1")
		// Fasthttp closes the reader on completion and on client disconnect.
		body := &xboxInstallStream{
			source: source, layout: layout, version: version, offset: offset,
			frame: make([]byte, sha256.Size+xboxdisc.ChunkSize),
		}
		payload := layout.Size() - offset
		frames := (payload + xboxdisc.ChunkSize - 1) / xboxdisc.ChunkSize
		length := payload + sha256.Size*frames
		if int64(int(length)) == length {
			return c.SendStream(body, int(length))
		}
		return c.SendStream(body)
	}
	defer source.Close()
	chunk, err := layout.Chunk(source, offset)
	if err != nil {
		return RespondServiceUnavailable(c, "Cannot read the Xbox disc", "Retry the download")
	}
	sum := sha256.Sum256(chunk)
	c.Set("X-Game-SHA256", hex.EncodeToString(sum[:]))
	return c.Send(chunk)
}

type xboxInstallStream struct {
	source  taterpak.ReadHandle
	layout  *xboxdisc.Layout
	version string
	offset  int64
	frame   []byte
	pending []byte
}

// Each frame carries a binary SHA-256 digest followed by up to one MiB of
// game data. Frame sizes follow the manifest total and the requested offset.
func (x *xboxInstallStream) fill() error {
	if len(x.pending) == 0 {
		n, err := x.layout.ReadChunk(x.source, x.offset, x.frame[sha256.Size:])
		if err != nil {
			return err
		}
		if raw, ok := x.source.(*os.File); ok && !gamelibrary.MatchesRawFileVersion(raw, x.version) {
			return errors.New("Xbox disc changed during transfer")
		}
		sum := sha256.Sum256(x.frame[sha256.Size : sha256.Size+n])
		copy(x.frame, sum[:])
		x.pending = x.frame[:sha256.Size+n]
		x.offset += int64(n)
	}
	return nil
}

func (x *xboxInstallStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := x.fill(); err != nil {
		return 0, err
	}
	n := copy(p, x.pending)
	x.pending = x.pending[n:]
	return n, nil
}

func (x *xboxInstallStream) WriteTo(w io.Writer) (int64, error) {
	var written int64
	for {
		if err := x.fill(); err != nil {
			if errors.Is(err, io.EOF) && x.offset == x.layout.Size() {
				err = nil
			}
			return written, err
		}
		n, err := w.Write(x.pending)
		written += int64(n)
		x.pending = x.pending[n:]
		if err != nil {
			return written, err
		}
		if len(x.pending) != 0 {
			return written, io.ErrShortWrite
		}
	}
}

func (x *xboxInstallStream) Close() error { return x.source.Close() }
