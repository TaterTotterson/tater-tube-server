package api

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
)

// The browser only needs a same-origin thumbnail. Never put playback URLs
// (which may include a player token) into the dashboard's image requests.
const dashboardArtworkPath = "/files/active-streams/artwork/"

func dashboardArtworkKey(a nzbfilesystem.ActiveStream) string {
	if a.CategoryID != "" && a.MediaPath != "" {
		return taterDisplayPayloadRevision([]any{taterRawLocalCategoryID(a.CategoryID), a.SourceIndex, a.MediaPath})
	}
	if a.Source == "Tube TV" || (a.Poster == "" && a.MediaTitle == "" && a.SeriesTitle == "" && a.Source != "Local") {
		return ""
	}
	return taterDisplayPayloadRevision([]any{a.Source, a.CategoryID, a.SourceIndex, a.MediaPath, a.MediaID, a.MediaTitle, a.SeriesTitle, a.FilePath, a.Poster})
}

// A player may have sent its original artwork link before the stream
// had a media path. Read only its local library identity or a cached
// Discovery image. Never request a URL supplied by a player.
func dashboardPosterSource(cfg *config.Config, a *nzbfilesystem.ActiveStream) string {
	if a.MediaPath != "" && a.CategoryID != "" {
		return ""
	}
	if u, err := url.Parse(a.Poster); err == nil {
		q := u.Query()
		switch u.Path {
		case "/api/v1/player/artwork/local":
			a.CategoryID = taterRawLocalCategoryID(q.Get("category_id"))
			a.SourceIndex = parseTaterInt(q.Get("source"), 0)
			a.MediaPath = taterLocalPathFromQuery(q)
		case "/api/v1/player/artwork/discovery":
			key := taterDiscoveryArtworkCacheKey(strings.ToLower(q.Get("media_type")), cleanTaterText(q.Get("title")), taterDiscoveryYear(q.Get("year")), strings.ToLower(q.Get("external_id")))
			if path, ok := findTaterDiscoveryArtworkCache(cfg, key); ok {
				return path
			}
		}
	}
	if a.Source == "Local" && filepath.IsAbs(a.FilePath) && (a.MediaPath == "" || a.CategoryID == "") {
		// Local direct play can start before the first playstate heartbeat.
		for _, cat := range cfg.LocalMedia.Categories {
			if cat.Enabled != nil && !*cat.Enabled {
				continue
			}
			for i, root := range taterLocalMediaCategoryPaths(cat) {
				rel, err := filepath.Rel(root, a.FilePath)
				if err == nil && filepath.IsLocal(rel) && rel != "." {
					a.CategoryID, a.SourceIndex, a.MediaPath = cat.ID, i, filepath.ToSlash(rel)
					return ""
				}
			}
		}
	}
	return ""
}

func (s *Server) dashboardPoster(ctx context.Context, cfg *config.Config, a nzbfilesystem.ActiveStream) []byte {
	if path := dashboardPosterSource(cfg, &a); path != "" {
		image, _ := taterArtworkThumbnailSized(path, taterArtworkPosterWidth, taterArtworkPosterHeight)
		return image
	}
	if !taterLocalMediaEnabled(cfg) {
		return nil
	}
	if a.MediaPath == "" || a.CategoryID == "" {
		if a.MediaTitle == "" && a.SeriesTitle == "" {
			return nil
		}
		a.MediaPath = ""
	}
	// Prefer the series poster to a season cover or an episode still.
	if cat, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(a.CategoryID)); ok && strings.EqualFold(cat.LibraryType, "tv") && a.MediaPath != "" {
		if path, ok := taterPlayerLocalArtworkPathForKind(cfg, cat.ID, a.SourceIndex, a.MediaPath, "series-poster"); ok {
			if image, err := taterArtworkThumbnailSized(path, taterArtworkPosterWidth, taterArtworkPosterHeight); err == nil && len(image) > 0 {
				return image
			}
		}
	}
	data, _ := s.taterDisplayArtwork(ctx, cfg, a)
	return data
}

func (s *Server) handleDashboardPoster(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	if s.streamTracker == nil || s.configManager == nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	cfg := s.configManager.GetConfig()
	if cfg == nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	key := c.Params("key")
	for _, stream := range s.streamTracker.GetActive() {
		if key == "" || dashboardArtworkKey(stream) != key {
			continue
		}
		if data := s.dashboardPoster(c.UserContext(), cfg, stream); len(data) > 0 {
			c.Set(fiber.HeaderCacheControl, "private, max-age=300")
			c.Set(fiber.HeaderContentType, "image/jpeg")
			return c.Send(data)
		}
		// No artwork is a normal state. An empty response triggers the
		// landscape fallback without replacing a working poster on each poll.
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.SendStatus(fiber.StatusNotFound)
}

// Tube TV's channel label is not the program identity. Keep both.
type tvProgram struct {
	title, category, path string
	source                int
	// A continuous channel connection outlives each program and break.
	segmentStarted   time.Time
	offset, duration float64
}

func dashboardProgram(row map[string]any) tvProgram {
	p := tvProgram{title: rowString(row, "title")}
	if !taterTVIsInterstitial(rowString(row, "kind")) {
		p.category = taterRawLocalCategoryID(rowString(row, "categoryId"))
		p.source = rowInt(row, "sourceIndex", 0)
		p.path = cleanLocalRelativePath(rowString(row, "path"))
	}
	return p
}

func (p tvProgram) apply(a *nzbfilesystem.ActiveStream) {
	a.MediaTitle, a.CategoryID, a.SourceIndex, a.MediaPath = p.title, p.category, p.source, p.path
	if !p.segmentStarted.IsZero() {
		a.PlaybackStart, a.MediaDuration = p.offset, p.duration
		a.PlaybackPosition = p.offset + max(0, time.Since(p.segmentStarted).Seconds())
		if p.duration > 0 {
			a.PlaybackPosition = min(a.PlaybackPosition, p.duration)
		}
	}
}

func (t *StreamTracker) setTVProgram(id string, p tvProgram) {
	if v, ok := t.streams.Load(id); ok {
		v.(*streamInternal).program.Store(&p)
	}
}
