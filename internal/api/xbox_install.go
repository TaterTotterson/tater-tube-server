package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
	"github.com/gofiber/fiber/v2"
	"golang.org/x/sync/singleflight"
)

type xboxInstallCache struct {
	mu      sync.Mutex
	layouts map[string]*xboxInstallImage
	parse   singleflight.Group
}

type xboxInstallImage struct {
	layout *xboxdisc.Layout
	cci    *xboxdisc.CCIIndex
}

func (x *xboxInstallCache) image(key string, parse func() (*xboxInstallImage, error)) (*xboxInstallImage, error) {
	x.mu.Lock()
	cached := x.layouts[key]
	x.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	result, err, _ := x.parse.Do(key, func() (any, error) {
		image, err := parse()
		if err != nil {
			return nil, err
		}
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.layouts == nil || len(x.layouts) >= 4 {
			x.layouts = make(map[string]*xboxInstallImage)
		}
		x.layouts[key] = image
		return image, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*xboxInstallImage), nil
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
	parts := idx.DownloadFiles(c.Params("id"))
	if len(parts) > 0 && strings.EqualFold(path.Ext(parts[0].Name), ".cci") {
		return s.openXboxCCI(c, idx, file, parts)
	}
	source, opened, err := idx.OpenConsoleFile(c.UserContext(), file.ID, &s.games.Paks)
	if err != nil {
		return nil, nil, RespondServiceUnavailable(c, "Cannot open the Xbox disc", "Check the file and TaterPak cache on the server")
	}
	if opened.Version != file.Version || opened.Size != file.Size {
		source.Close()
		return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Refresh Game Center.", "")
	}
	key := idx.Settings.Root + "\x00" + file.ID + "\x00" + file.Version
	image, err := s.xboxInstalls.image(key, func() (*xboxInstallImage, error) {
		layout, err := xboxdisc.Parse(source, file.Size)
		return &xboxInstallImage{layout: layout}, err
	})
	if err != nil {
		source.Close()
		return nil, nil, xboxInstallReadError(c, err)
	}
	c.Set("X-Game-Version", file.Version)
	c.Type("bin")
	return source, image.layout, nil
}

// A split CCI is exposed to the disc parser as one logical image. The
// cached sector index owns no descriptors. Each request pins its own parts.
type xboxCCISource struct {
	*io.SectionReader
	handles []taterpak.ReadHandle
	parts   []gamelibrary.File
}

func (x *xboxCCISource) Close() error {
	var err error
	for _, handle := range x.handles {
		err = errors.Join(err, handle.Close())
	}
	return err
}

func (x *xboxCCISource) unchanged() bool {
	for i, handle := range x.handles {
		if raw, ok := handle.(*os.File); ok && !gamelibrary.MatchesRawFileVersion(raw, x.parts[i].Version) {
			return false
		}
	}
	return true
}

func (s *Server) openXboxCCI(c *fiber.Ctx, idx *gamelibrary.Index, disc gamelibrary.File, parts []gamelibrary.File) (taterpak.ReadHandle, *xboxdisc.Layout, error) {
	source := &xboxCCISource{parts: parts}
	success := false
	defer func() {
		if !success {
			source.Close()
		}
	}()
	readers := make([]io.ReaderAt, 0, len(parts))
	sizes := make([]int64, 0, len(parts))
	for _, part := range parts {
		f, opened, err := idx.OpenConsoleFile(c.UserContext(), part.ID, &s.games.Paks)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "A CCI part changed or is missing. Refresh Game Center.", "")
		}
		if err != nil {
			return nil, nil, RespondServiceUnavailable(c, "Cannot open the Xbox disc", "Check that the CCI parts are available on the server")
		}
		source.handles = append(source.handles, f)
		if opened.Version != part.Version || opened.Size != part.Size {
			return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Refresh Game Center.", "")
		}
		readers = append(readers, f)
		sizes = append(sizes, part.Size)
	}
	key := idx.Settings.Root + "\x00" + disc.ID + "\x00" + disc.Version
	image, err := s.xboxInstalls.image(key, func() (*xboxInstallImage, error) {
		index, err := xboxdisc.IndexCCI(readers, sizes)
		if err != nil {
			return nil, err
		}
		decoded := index.Image(readers)
		layout, err := xboxdisc.Parse(decoded, decoded.Size())
		return &xboxInstallImage{layout: layout, cci: index}, err
	})
	if err != nil {
		return nil, nil, xboxInstallReadError(c, err)
	}
	if !source.unchanged() {
		return nil, nil, RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Refresh Game Center.", "")
	}
	source.SectionReader = image.cci.Image(readers)
	c.Set("X-Game-Version", disc.Version)
	c.Type("bin")
	success = true
	return source, image.layout, nil
}

func xboxInstallReadError(c *fiber.Ctx, err error) error {
	if errors.Is(err, xboxdisc.ErrUnsupported) {
		return RespondError(c, 422, "XBOX_DISC_FORMAT", "This disc cannot be installed on FATX", err.Error())
	}
	return RespondServiceUnavailable(c, "Cannot read the Xbox disc", "")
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
	if !xboxInstallSourceUnchanged(source, version) {
		return RespondError(c, 409, "XBOX_DISC_CHANGED", "The disc changed. Install it again.", "")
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

func xboxInstallSourceUnchanged(source taterpak.ReadHandle, version string) bool {
	switch src := source.(type) {
	case *os.File:
		return gamelibrary.MatchesRawFileVersion(src, version)
	case *xboxCCISource:
		return src.unchanged()
	default:
		return true
	}
}

// Each frame carries a binary SHA-256 digest followed by up to one MiB of
// game data. Frame sizes follow the manifest total and the requested offset.
func (x *xboxInstallStream) fill() error {
	if len(x.pending) == 0 {
		n, err := x.layout.ReadChunk(x.source, x.offset, x.frame[sha256.Size:])
		if err != nil {
			return err
		}
		if !xboxInstallSourceUnchanged(x.source, x.version) {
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
