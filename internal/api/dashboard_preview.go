package api

import (
	"math"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
)

const dashboardPreviewPath = "/files/active-streams/preview/"

type dashboardStream struct {
	nzbfilesystem.ActiveStream
	SeekPreview string `json:"seek_preview,omitempty"`
}

// A direct reader can be minutes ahead of the viewer. Use the paired player's
// latest position for both the dashboard progress bar and the image, without
// changing the underlying transfer statistics or playback history.
func (t *StreamTracker) dashboardPlayback(a nzbfilesystem.ActiveStream) nzbfilesystem.ActiveStream {
	if a.PlayerID == "" || a.Source == "Tube TV" || a.MediaPath == "" {
		return a
	}
	v, _ := t.playbackPresences.Load(strings.ToLower(strings.TrimSpace(a.PlayerID)))
	if p, ok := v.(nzbfilesystem.ActiveStream); ok && p.MediaPath == a.MediaPath &&
		p.CategoryID == a.CategoryID && p.SourceIndex == a.SourceIndex &&
		playbackWithin(time.Since(p.LastActivity), playerPlaybackPresenceWindow) {
		a.PlaybackPosition = p.PlaybackPosition
		if p.MediaDuration > 0 {
			a.MediaDuration = p.MediaDuration
		}
	}
	return a
}

// Computing the URL must not touch network storage on every dashboard poll.
// Only the image request opens a sidecar, once per visible ten-second frame.
func dashboardPreviewFrame(a nzbfilesystem.ActiveStream) int {
	path := a.MediaPath
	if path == "" || a.CategoryID == "" {
		// Older players sometimes report the local identity only in the poster link.
		if u, err := url.Parse(a.Poster); err == nil && u.Path == "/api/v1/player/artwork/local" {
			path = taterLocalPathFromQuery(u.Query())
		} else if a.Source == "Local" && filepath.IsAbs(a.FilePath) {
			path = a.FilePath
		} else {
			return -1
		}
	}
	if !isMediaExtension(filepath.Ext(path)) || a.PlaybackPosition < 0 ||
		math.IsNaN(a.PlaybackPosition) || math.IsInf(a.PlaybackPosition, 0) {
		return -1
	}
	return int(min(a.PlaybackPosition*1000/taterSeekIntervalMS, taterBIFMaxFrames-1))
}

func (t *StreamTracker) dashboardStreams(streams []nzbfilesystem.ActiveStream) []dashboardStream {
	rows := make([]dashboardStream, 0, len(streams))
	for _, stream := range streams {
		row := dashboardStream{ActiveStream: t.dashboardPlayback(stream)}
		key := dashboardArtworkKey(stream)
		// Read the legacy local identity before replacing the player's artwork URL.
		if frame := dashboardPreviewFrame(row.ActiveStream); key != "" && frame >= 0 {
			row.SeekPreview = "/api" + dashboardPreviewPath + key + "/" + strconv.Itoa(frame)
		}
		row.Poster, row.Backdrop = "", ""
		if key != "" {
			row.Poster = "/api" + dashboardArtworkPath + key
		}
		rows = append(rows, row)
	}
	return rows
}

func dashboardVideoPath(cfg *config.Config, a nzbfilesystem.ActiveStream) string {
	if !taterLocalMediaEnabled(cfg) {
		return ""
	}
	// Direct play may only have a local filename before its first heartbeat.
	dashboardPosterSource(cfg, &a)
	cat, ok := taterLocalMediaCategory(cfg, a.CategoryID)
	if !ok || !filepath.IsLocal(a.MediaPath) || !isMediaExtension(filepath.Ext(a.MediaPath)) {
		return ""
	}
	roots := taterLocalMediaCategoryPaths(cat)
	if a.SourceIndex < 0 || a.SourceIndex >= len(roots) {
		return ""
	}
	root, err := filepath.Abs(roots[a.SourceIndex])
	if err != nil {
		return ""
	}
	path, err := safeLocalPath(root, a.MediaPath)
	if err != nil {
		return ""
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !taterLocalLibraryPathWithinRoot(resolved, resolvedRoot) {
		return ""
	}
	return path
}

func (s *Server) handleDashboardPreview(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	frame, err := strconv.Atoi(c.Params("frame"))
	if err != nil || frame < 0 || frame >= taterBIFMaxFrames || s.streamTracker == nil || s.configManager == nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	for _, stream := range s.streamTracker.GetActive() {
		if dashboardArtworkKey(stream) != c.Params("key") {
			continue
		}
		// A poll can land just before a frame boundary. Allow its image to
		// finish, but never accept arbitrary seeks or client-supplied paths.
		current := dashboardPreviewFrame(s.streamTracker.dashboardPlayback(stream))
		if frame != current && frame != current-1 {
			continue
		}
		path := dashboardVideoPath(s.configManager.GetConfig(), stream)
		if path == "" {
			return c.SendStatus(fiber.StatusNoContent)
		}
		image, timestamp := s.taterSeekThumbnail(c.UserContext(), path, int64(frame)*taterSeekIntervalMS)
		if len(image) == 0 {
			return c.SendStatus(fiber.StatusNoContent)
		}
		c.Set(fiber.HeaderCacheControl, "private, max-age=60")
		c.Set(fiber.HeaderContentType, "image/jpeg")
		c.Set("X-Thumbnail-Timestamp-Ms", strconv.FormatInt(timestamp, 10))
		return c.Send(image)
	}
	return c.SendStatus(fiber.StatusNotFound)
}
