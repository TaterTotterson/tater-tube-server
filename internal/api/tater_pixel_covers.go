package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
)

// Covers are a shared library resource. Picks remain short-lived and per profile.
var pixelKinds = [...]string{"movie", "show", "game"}

type pixelSettings struct {
	Enabled     bool              `json:"enabled"`
	Generations map[string]string `json:"generations"`
}

type pixelCounts struct {
	Total int `json:"total"`
	Ready int `json:"ready"`
}

type pixelItem struct {
	id, key, generation             string
	kind, title, genre, description string
	root, source, destination       string
	// Only game indexes can resolve opaque artwork IDs, including Libretro.
	games *gamelibrary.Index
}

type pixelLease struct {
	item     pixelItem
	id, core string
	expires  time.Time
}

type pixelArtState struct {
	sync.Mutex
	dir         string
	settings    pixelSettings
	workers     map[string]time.Time
	editors     map[string]bool
	references  []string
	current     *pixelLease
	records     map[string]database.RetroCover
	games       *gamelibrary.Index
	video       *taterLocalVideoIndex
	items       map[string]pixelItem
	counts      map[string]*pixelCounts
	pending     []string
	failures    map[string]time.Time
	writeErrors map[string]string
	gameStamp   string
}

func pixelHash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

func (p *pixelArtState) heartbeat(worker string, enabled, edit bool) {
	p.Lock()
	defer p.Unlock()
	if p.workers == nil {
		p.workers = make(map[string]time.Time)
		p.editors = make(map[string]bool)
	}
	if enabled {
		p.editors[worker] = edit
		p.workers[worker] = time.Now().Add(90 * time.Second)
	} else {
		delete(p.workers, worker)
		delete(p.editors, worker)
		if p.current != nil && p.current.core == worker {
			p.current = nil
		}
	}
}

func (p *pixelArtState) configure(cfg *config.Config) error {
	dir := taterLocalLibraryDataDir(cfg)
	if dir == p.dir {
		return nil
	}
	var settings pixelSettings
	raw, err := os.ReadFile(filepath.Join(dir, "retro-covers.json"))
	if err == nil {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	p.dir, p.settings = dir, settings
	p.writeErrors = nil
	p.records, p.items, p.current, p.failures = nil, nil, nil, nil
	p.counts, p.pending, p.references, p.video, p.games = nil, nil, nil, nil, nil
	return nil
}

// Use the immutable scan snapshots to rebuild the work list only after a
// library or settings change. No per-title filesystem checks on player paths.
func (s *Server) pixelIndex(ctx context.Context) error {
	p := &s.pixelArt // caller holds the lock
	cfg := s.configManager.GetConfig()
	if err := p.configure(cfg); err != nil {
		return err
	}
	if !p.settings.Enabled {
		return nil
	}
	games, dir := s.games.Snapshot()
	if dir != s.gameDir() {
		games = nil
	}
	var videos []taterLocalVideoIndex
	var first *taterLocalVideoIndex
	if taterLocalMediaEnabled(cfg) {
		if index, ok := taterFreshLocalLibraryIndex(cfg); ok && len(index.Videos) > 0 {
			videos = index.Videos
			first = &videos[0]
		}
	}
	if p.items != nil && p.games == games && p.video == first {
		return nil
	}
	if p.records == nil {
		records, err := s.queueRepo.RetroCovers(ctx)
		if err != nil {
			return err
		}
		p.records = records
	}
	p.games, p.video = games, first
	p.items = make(map[string]pixelItem)
	p.counts = make(map[string]*pixelCounts)
	p.references, p.pending = nil, nil
	oldFailures, oldErrors := p.failures, p.writeErrors
	p.failures = make(map[string]time.Time)
	p.writeErrors = make(map[string]string)
	for _, kind := range pixelKinds {
		p.counts[kind] = &pixelCounts{}
	}
	gameVersions := sha256.New()
	p.gameStamp = ""
	add := func(item pixelItem, sourceRevision string) {
		if item.title == "" || item.id == "" || p.counts[item.kind] == nil {
			return
		}
		if _, ok := p.items[item.id]; ok {
			return
		}
		item.key = pixelHash(item.kind, item.root, item.id)
		item.generation = pixelHash(p.settings.Generations[item.kind], sourceRevision)
		p.items[item.id] = item
		record := p.records[item.key]
		if item.kind == "game" && record.Version != "" {
			gameVersions.Write([]byte(item.id + record.Version))
			p.gameStamp = record.Version
		}
		p.counts[item.kind].Total++
		if message := oldErrors[item.id]; message != "" && record.Generation != item.generation {
			p.writeErrors[item.id] = message
			p.failures[item.id] = oldFailures[item.id]
		}
		if record.Version != "" && record.Generation == item.generation {
			p.counts[item.kind].Ready++
		} else if item.source != "" && !item.online() {
			p.references = append(p.references, item.id)
		} else {
			p.pending = append(p.pending, item.id)
		}
	}
	for _, v := range videos {
		category, ok := taterLocalMediaCategory(cfg, v.CategoryID)
		roots := taterLocalMediaCategoryPaths(category)
		if !ok || v.SourceIndex < 0 || v.SourceIndex >= len(roots) {
			continue
		}
		dir := path.Dir(v.Path)
		if v.MediaType == "show" {
			dir = v.Path
		}
		name := pixelFilename(v.Path, v.ID, v.MediaType == "show")
		add(pixelItem{id: v.ID, kind: v.MediaType, title: v.Title, genre: strings.Join(v.Genres, ", "), description: v.Description,
			root: roots[v.SourceIndex], source: v.ArtworkRef, destination: path.Join(dir, "Tater Pixel", name)},
			fmt.Sprintf("%s:%d", v.ArtworkRef, v.ArtworkUpdated))
	}
	if games != nil {
		for _, g := range games.Catalog.Games {
			dir, name, ok := games.PixelLocation(g.ID)
			if !ok {
				continue
			}
			add(pixelItem{id: g.ID, kind: "game", title: g.Title, genre: g.Genre, description: g.Description,
				root: games.Settings.Root, source: g.Art, games: games, destination: path.Join(dir, pixelFilename(name, g.ID, false))}, games.PixelSourceVersion(g.Art))
		}
	}
	if p.gameStamp != "" {
		p.gameStamp = hex.EncodeToString(gameVersions.Sum(nil))
	}
	if p.current != nil {
		item := p.items[p.current.item.id]
		if item.key != p.current.item.key || item.generation != p.current.item.generation {
			p.current = nil
		}
	}
	return nil
}

func pixelFilename(source, id string, show bool) string {
	name := path.Base(source)
	if !show {
		name = strings.TrimSuffix(name, path.Ext(name))
	}
	r := []rune(name)
	return string(r[:min(48, len(r))]) + " [" + pixelHash(id)[:12] + "].png"
}

func (s *Server) handlePixelSettings(c *fiber.Ctx) error {
	p := &s.pixelArt
	p.Lock()
	defer p.Unlock()
	if err := p.configure(s.configManager.GetConfig()); err != nil {
		return RespondInternalError(c, "Could not read Retro cover settings", "")
	}
	if c.Method() == fiber.MethodPost {
		var req struct {
			Enabled    *bool  `json:"enabled"`
			Regenerate string `json:"regenerate"`
			Retry      bool   `json:"retry"`
		}
		if len(c.Body()) > 1024 || c.BodyParser(&req) != nil {
			return RespondValidationError(c, "Invalid Retro cover action", "")
		}
		if req.Retry {
			if req.Enabled != nil || req.Regenerate != "" || !p.settings.Enabled {
				return RespondValidationError(c, "Enable Retro covers and retry separately", "")
			}
			// Keep completed covers and any active lease. Move failed requests
			// to the front of their original queues without regenerating them.
			retry := func(queue []string) {
				n := 0
				for i, id := range queue {
					if _, failed := p.failures[id]; failed {
						queue[i], queue[n] = queue[n], queue[i]
						n++
					}
				}
			}
			retry(p.references)
			retry(p.pending)
			clear(p.failures)
			clear(p.writeErrors)
		} else {
			if (req.Enabled != nil) == (req.Regenerate != "") {
				return RespondValidationError(c, "Choose a setting or a library to regenerate", "")
			}
			next := p.settings
			if req.Enabled != nil {
				next.Enabled = *req.Enabled
			} else {
				if !next.Enabled {
					return RespondValidationError(c, "Enable Retro covers first", "")
				}
				stamp, err := randomHex(16)
				if err != nil {
					return RespondInternalError(c, "Could not queue regeneration", "")
				}
				next.Generations = make(map[string]string)
				matched := false
				for _, kind := range pixelKinds {
					next.Generations[kind] = p.settings.Generations[kind]
					if req.Regenerate == "all" || req.Regenerate == kind {
						matched = true
						next.Generations[kind] = stamp
					}
				}
				if !matched {
					return RespondValidationError(c, "Unknown library", "")
				}
			}
			if err := writeTaterJSON(filepath.Join(p.dir, "retro-covers.json"), next); err != nil {
				return RespondInternalError(c, "Could not save Retro cover settings", "")
			}
			p.settings, p.items = next, nil
			if !next.Enabled {
				p.writeErrors = nil
				p.references = nil
				p.current, p.pending, p.counts, p.games, p.video, p.failures = nil, nil, nil, nil, nil, nil
			}
		}
	}
	if err := s.pixelIndex(c.UserContext()); err != nil {
		return RespondInternalError(c, "Could not load Retro covers", "")
	}
	now := time.Now()
	edit := false
	for id, expires := range p.workers {
		if !now.Before(expires) {
			delete(p.workers, id)
			delete(p.editors, id)
		} else {
			edit = edit || p.editors[id]
		}
	}
	title := ""
	if p.current != nil && now.Before(p.current.expires) {
		title = p.current.item.title
	}
	var writeError, first string
	for id, message := range p.writeErrors {
		if first == "" || id < first {
			first, writeError = id, message
		}
	}
	return RespondSuccess(c, fiber.Map{"writeError": writeError, "enabled": p.settings.Enabled, "edit": edit, "connected": len(p.workers) > 0, "paused": s.BackgroundPlayback().Active(),
		"libraries": p.counts, "current": title, "failures": len(p.failures)})
}
