package api

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
)

type taterPlayerSeekPreview struct {
	ThumbnailURL string `json:"thumbnail_url"`
	IntervalMS   int    `json:"interval_ms"`
}

func (s *Server) openTaterSeekPreview(ctx context.Context, path string) (*os.File, int64, bool) {
	if s.queueRepo == nil {
		return nil, 0, false
	}
	media, err := os.Stat(path)
	if err != nil || !media.Mode().IsRegular() {
		return nil, 0, false
	}
	archivePath := taterSeekPreviewPath(path)
	archive, err := os.Lstat(archivePath)
	if err != nil || !archive.Mode().IsRegular() {
		return nil, 0, false
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return nil, 0, false
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(archive, opened) {
		_ = file.Close()
		return nil, 0, false
	}
	record, found, err := s.queueRepo.GetTaterSeekPreview(ctx, path)
	if err == nil && found && taterSeekPreviewSourceMatches(record, media) && taterSeekPreviewArchiveMatches(record, opened) {
		return file, opened.Size(), true
	}

	// The Processor may be mounted at a different path and has its own DB.
	// Adopt an archive only when both its header and the media fingerprint match.
	identity := taterSeekBIFFingerprint(file, media.Size())
	if identity == "" {
		_ = file.Close()
		return nil, 0, false
	}
	fingerprint, fingerprintErr := taterMediaSampleFingerprint(path, media.Size())
	current, statErr := os.Stat(path)
	_, _, archiveErr := readTaterSeekBIFFrame(file, opened.Size(), 0)
	if fingerprintErr != nil || statErr != nil || archiveErr != nil || identity != fingerprint ||
		!os.SameFile(media, current) || current.Size() != media.Size() || !current.ModTime().Equal(media.ModTime()) {
		_ = file.Close()
		return nil, 0, false
	}
	_ = saveTaterSeekPreview(ctx, s.queueRepo, path, media, opened, fingerprint)
	return file, opened.Size(), true
}

func (s *Server) taterSeekPreviewForPlayback(c *fiber.Ctx, cfg *config.Config, streamURL string) *taterPlayerSeekPreview {
	if s.queueRepo == nil {
		return nil
	}
	path, found, err := taterPlaybackLocalSourcePath(cfg, streamURL)
	if err != nil || !found {
		return nil
	}
	file, _, found := s.openTaterSeekPreview(c.UserContext(), path)
	if !found {
		return nil
	}
	_ = file.Close()
	stream, err := url.Parse(streamURL)
	if err != nil {
		return nil
	}
	params := stream.Query()
	query := url.Values{
		"category_id": {params.Get("category_id")},
		"source":      {params.Get("source")},
		"path":        {taterLocalPathFromQuery(params)},
	}
	return &taterPlayerSeekPreview{
		ThumbnailURL: strings.TrimRight(resolveBaseURL(c, ""), "/") + "/api/v1/player/seek-preview?" + query.Encode(),
		IntervalMS:   taterSeekIntervalMS,
	}
}

// Both the player and dashboard read existing, verified archives. A cache
// miss must never start a scan, transcode or preview generation.
func (s *Server) taterSeekThumbnail(ctx context.Context, path string, position int64) ([]byte, int64) {
	file, size, found := s.openTaterSeekPreview(ctx, path)
	if !found {
		return nil, 0
	}
	defer file.Close()
	thumbnail, timestamp, err := readTaterSeekBIFFrame(file, size, position)
	if err != nil {
		return nil, 0
	}
	return thumbnail, timestamp
}

func (s *Server) handleTaterPlayerSeekPreview(c *fiber.Ctx) error {
	cfg, _, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	position, err := strconv.ParseInt(c.Query("position_ms"), 10, 64)
	if err != nil || position < 0 {
		return RespondValidationError(c, "Invalid preview position", "position_ms must be a nonnegative integer")
	}
	query := url.Values{
		"category_id": {c.Query("category_id")},
		"source":      {c.Query("source")},
		"path":        {c.Query("path")},
	}
	stream := url.URL{Path: "/api/tater/local/stream", RawQuery: query.Encode()}
	path, found, err := taterPlaybackLocalSourcePath(cfg, stream.String())
	if err != nil || !found {
		return RespondNotFound(c, "Seek preview", "")
	}
	thumbnail, timestamp := s.taterSeekThumbnail(c.UserContext(), path, position)
	if len(thumbnail) == 0 {
		return RespondNotFound(c, "Seek preview", "")
	}
	c.Set(fiber.HeaderContentType, "image/jpeg")
	c.Set(fiber.HeaderCacheControl, "private, no-cache")
	c.Set("X-Thumbnail-Timestamp-Ms", strconv.FormatInt(timestamp, 10))
	return c.Send(thumbnail)
}
