package api

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
)

func pixelMediaID(cfg *config.Config, category string, source int, rel string) string {
	cat, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(category))
	if !ok {
		return ""
	}
	rel = cleanLocalRelativePath(rel)
	switch strings.ToLower(strings.TrimSpace(cat.LibraryType)) {
	case "movies":
		return taterVideoMediaID(cat.ID, source, "movie", rel)
	case "tv":
		show, _, _ := strings.Cut(rel, "/")
		return taterVideoMediaID(cat.ID, source, "show", show)
	}
	return ""
}

// Preserve the original poster fields for play history, regular players and
// fallback. The signed-in Retro client explicitly requests the extra variant.
func (s *Server) pixelPosters(c *fiber.Ctx, cfg *config.Config, token string, rows []taterUsenetItem) {
	if c.Get("X-Tater-Retro") != "1" {
		return
	}
	p := &s.pixelArt
	p.Lock()
	defer p.Unlock()
	if s.pixelIndex(c.UserContext()) != nil || !p.settings.Enabled {
		return
	}
	base := resolveBaseURL(c, "")
	for n := range rows {
		row := &rows[n]
		id := pixelMediaID(cfg, row.CategoryID, row.SourceIndex, row.Path)
		if id == "" {
			continue
		}
		record := p.records[p.items[id].key]
		if record.Version == "" {
			continue
		}
		src := taterPlayerLocalArtworkURL(base, token, row.CategoryID, row.SourceIndex, row.Path)
		if src != "" {
			row.PixelPoster = src + "&pixel=" + record.Version
		}
	}
}

func (s *Server) pixelGameCatalog(c *fiber.Ctx, idx *gamelibrary.Index) (string, gamelibrary.Catalog) {
	catalog := idx.Catalog
	if c.Get("X-Tater-Retro") != "1" {
		return idx.Revision, catalog
	}
	p := &s.pixelArt
	p.Lock()
	defer p.Unlock()
	if s.pixelIndex(c.UserContext()) != nil || !p.settings.Enabled || p.games != idx || p.gameStamp == "" {
		return idx.Revision, catalog
	}
	tag := pixelHash(idx.Revision, p.gameStamp)
	if c.Get("If-None-Match") == `"`+tag+`"` {
		return tag, catalog
	}
	catalog.Games = slices.Clone(catalog.Games)
	for n := range catalog.Games {
		g := &catalog.Games[n]
		if rec := p.records[p.items[g.ID].key]; rec.Version != "" {
			g.PixelArt = g.ID + "-" + rec.Version
		}
	}
	return tag, catalog
}

// Open only indexed covers under the current root. Requeue a missing copy
// without taking down the ordinary artwork endpoint.
func (s *Server) pixelBytes(c *fiber.Ctx, id string) ([]byte, string) {
	p := &s.pixelArt
	p.Lock()
	if s.pixelIndex(c.UserContext()) != nil || !p.settings.Enabled {
		p.Unlock()
		return nil, ""
	}
	item, ok := p.items[id]
	rec := p.records[item.key]
	dir, rel := item.location(p.dir, rec.Cached)
	p.Unlock()
	if !ok || rec.Version == "" {
		return nil, ""
	}
	f, err := os.OpenInRoot(dir, filepath.FromSlash(rel))
	if err == nil {
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, pixelMaxBytes+1))
		if err == nil && len(data) <= pixelMaxBytes && bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			return data, rec.Version
		}
	}
	p.Lock()
	defer p.Unlock()
	if p.records[item.key] == rec {
		delete(p.records, item.key)
		p.items = nil
	}
	return nil, ""
}
