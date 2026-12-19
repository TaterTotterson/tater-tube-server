package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/artwork"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/gofiber/fiber/v2"
)

const pixelMaxBytes = 160 << 10

func (i pixelItem) online() bool {
	return i.games != nil && strings.HasSuffix(i.source, "-libretro1")
}

// A Core never receives a local path, provider URL, player token or ROM.
// References are re-encoded bounded thumbnails, even for user-supplied images.
func (i pixelItem) reference(ctx context.Context, gameDir string) ([]byte, error) {
	if i.source == "" {
		return nil, nil
	}
	var f io.ReadCloser
	var err error
	if i.games != nil {
		id, _, _ := strings.Cut(i.source, "-")
		f, _, err = i.games.Open(id)
		if err != nil && i.online() {
			f, _, err = i.games.Cover(ctx, gameDir, id)
			if errors.Is(err, fs.ErrNotExist) && artwork.WriteMessage(err) == "" {
				return nil, nil
			}
		}
	} else {
		f, err = os.OpenInRoot(i.root, filepath.FromSlash(i.source))
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, taterMusicArtworkMaximumBytes+1))
	if err != nil {
		return nil, err
	}
	return taterArtworkThumbnailBytes(raw)
}

func (p *pixelArtState) next(edit bool, now time.Time) (pixelItem, bool) {
	// Keep the leased ID in the queue until success, including across a
	// disconnect. Separate lists avoid walking thousands of blocked posters.
	for _, queue := range []*[]string{&p.references, &p.pending} {
		if queue == &p.references && !edit {
			continue
		}
		for n := len(*queue); n > 0; n-- {
			id := (*queue)[0]
			*queue = (*queue)[1:]
			item := p.items[id]
			if p.records[item.key].Generation == item.generation {
				continue
			}
			*queue = append(*queue, id)
			if !now.Before(p.failures[id]) {
				return item, true
			}
		}
	}
	return pixelItem{}, false
}

func (s *Server) claimPixelCover(c *fiber.Ctx, core, active string, edit bool) error {
	p := &s.pixelArt
	p.Lock()
	defer p.Unlock()
	if err := s.pixelIndex(c.UserContext()); err != nil {
		return RespondInternalError(c, "Could not read Retro covers", "")
	}
	now := time.Now()
	paused := s.BackgroundPlayback().Active()
	if p.current != nil && (paused || !now.Before(p.current.expires)) {
		p.current = nil
	}
	if active != "" {
		valid := p.current != nil && p.current.id == active && p.current.core == core
		return RespondSuccess(c, fiber.Map{"cancel_cover": !valid})
	}
	if !p.settings.Enabled || paused || p.current != nil {
		return RespondSuccess(c, fiber.Map{})
	}
	item, ok := p.next(edit, now)
	if !ok {
		return RespondSuccess(c, fiber.Map{})
	}
	id, err := randomHex(16)
	if err != nil {
		return RespondInternalError(c, "Could not assign Retro cover", "")
	}
	job := &pixelLease{item: item, id: id, core: core, expires: now.Add(retroArtLease)}
	p.current = job
	// Do not hold the scheduler lock during a NAS/Libretro read.
	p.Unlock()
	// Probe the actual destination before spending time on a render.
	var ref []byte
	if err = savePixelCover(item.root, item.destination, id, nil); err == nil {
		ref, err = item.reference(c.UserContext(), s.gameDir())
	}
	p.Lock()
	if job != p.current {
		return RespondSuccess(c, fiber.Map{})
	}
	if err != nil || s.BackgroundPlayback().Active() {
		if err != nil {
			p.failures[item.id] = now.Add(15 * time.Minute)
			if message := artwork.WriteMessage(err); message != "" {
				p.writeErrors[item.id] = message
			}
		}
		p.current = nil
		return RespondSuccess(c, fiber.Map{})
	}
	delete(p.writeErrors, item.id)
	delete(p.failures, item.id)
	// A Libretro candidate can be a miss. Probe it before deciding whether
	// Edit is necessary. Keep a hit out of the Generate queue from now on.
	if !edit && len(ref) > 0 {
		p.current = nil
		// next moved the leased ID to the end. A rescan may have reordered it.
		if n := len(p.pending); n > 0 && p.pending[n-1] == item.id {
			p.pending = p.pending[:n-1]
		} else {
			p.pending = slices.DeleteFunc(p.pending, func(id string) bool { return id == item.id })
		}
		p.references = append(p.references, item.id)
		return RespondSuccess(c, fiber.Map{})
	}
	return RespondSuccess(c, fiber.Map{"job": fiber.Map{
		"id": id, "cover": true, "kind": item.kind, "title": retroArtText(item.title, 140), "genre": retroArtText(item.genre, 64),
		"description": retroArtText(item.description, 300), "reference": base64.StdEncoding.EncodeToString(ref),
	}})
}

func decodePixelCover(encoded string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(b) > pixelMaxBytes {
		return nil, fs.ErrInvalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 384 || cfg.Height > 384 {
		return nil, fs.ErrInvalid
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	// Strip trailing data and metadata before publishing a worker's image.
	var out bytes.Buffer
	if err = png.Encode(&out, img); err != nil || out.Len() > pixelMaxBytes {
		return nil, fs.ErrInvalid
	}
	return out.Bytes(), nil
}

func (i pixelItem) location(dir string, cached bool) (string, string) {
	if cached {
		return dir, path.Join("Tater Pixel", i.kind, i.key+".png")
	}
	return i.root, i.destination
}

// A nil payload checks create and remove access to the same directory used
// for the atomic replacement. Neither operation touches the current image.
func savePixelCover(dir, rel, id string, data []byte) (err error) {
	defer func() { err = artwork.CannotWrite(filepath.Join(dir, filepath.Dir(rel)), err) }()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// Do not recreate a missing library tree or follow a linked art folder.
	parent := "."
	create := false
	for part := range strings.SplitSeq(path.Dir(rel), "/") {
		if part == "Tater Pixel" {
			create = true
		}
		parent = path.Join(parent, part)
		fi, err := root.Lstat(parent)
		if create && errors.Is(err, fs.ErrNotExist) {
			if err = root.Mkdir(parent, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			fi, err = root.Lstat(parent)
		}
		if err != nil || !fi.IsDir() {
			return fs.ErrInvalid
		}
	}
	if !create {
		return fs.ErrInvalid
	}
	if fi, err := root.Lstat(rel); err == nil {
		if !fi.Mode().IsRegular() {
			return fs.ErrInvalid
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := path.Join(parent, ".pixel-"+id+".tmp")
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.Join(f.Close(), root.Remove(tmp))
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, rel)
}

func (s *Server) completePixelCover(c *fiber.Ctx, core, id, encoded string) error {
	p := &s.pixelArt
	p.Lock()
	defer p.Unlock()
	if err := s.pixelIndex(c.UserContext()); err != nil {
		return RespondInternalError(c, "Could not read Retro covers", "")
	}
	job := p.current
	if job == nil || job.id != id || job.core != core || !time.Now().Before(job.expires) {
		return RespondNotFound(c, "Retro cover request", id)
	}
	item := job.item
	p.current = nil
	if encoded == "" {
		p.failures[item.id] = time.Now().Add(15 * time.Minute)
		return RespondSuccess(c, fiber.Map{})
	}
	data, err := decodePixelCover(encoded)
	if err != nil {
		return RespondValidationError(c, "Expected a small Retro PNG cover", "")
	}
	record := database.RetroCover{Generation: item.generation, Version: id}
	if err = savePixelCover(item.root, item.destination, id, data); err != nil {
		p.writeErrors[item.id] = artwork.WriteMessage(err)
	} else {
		err = s.queueRepo.SaveRetroCover(c.UserContext(), item.key, record)
	}
	if err != nil {
		p.failures[item.id] = time.Now().Add(15 * time.Minute)
		return RespondInternalError(c, "Could not save Retro cover", "")
	}
	delete(p.failures, item.id)
	delete(p.writeErrors, item.id)
	p.records[item.key] = record
	p.counts[item.kind].Ready++
	if item.kind == "game" {
		p.gameStamp = id
	}
	return RespondSuccess(c, fiber.Map{})
}
