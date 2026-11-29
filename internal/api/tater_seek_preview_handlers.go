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
	record, found, err := s.queueRepo.GetTaterSeekPreview(ctx, path)
	if err != nil || !found {
		return nil, 0, false
	}
	media, err := os.Stat(path)
	if err != nil || !taterSeekPreviewSourceMatches(record, media) {
		return nil, 0, false
	}
	archivePath := taterSeekPreviewPath(path)
	archive, err := os.Lstat(archivePath)
	if err != nil || !taterSeekPreviewArchiveMatches(record, archive) {
		return nil, 0, false
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return nil, 0, false
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(archive, opened) || !taterSeekPreviewArchiveMatches(record, opened) {
		_ = file.Close()
		return nil, 0, false
	}
	return file, opened.Size(), true
}

func (s *Server) taterSeekPreviewForPlayback(c *fiber.Ctx, cfg *config.Config, streamURL string) *taterPlayerSeekPreview {
	if !taterSeekPreviewsEnabled(cfg) || s.queueRepo == nil {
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

func (s *Server) handleTaterPlayerSeekPreview(c *fiber.Ctx) error {
	cfg, _, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	position, err := strconv.ParseInt(c.Query("position_ms"), 10, 64)
	if err != nil || position < 0 {
		return RespondValidationError(c, "Invalid preview position", "position_ms must be a nonnegative integer")
	}
	if !taterSeekPreviewsEnabled(cfg) {
		return RespondNotFound(c, "Seek preview", "")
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
	file, size, found := s.openTaterSeekPreview(c.UserContext(), path)
	if !found {
		return RespondNotFound(c, "Seek preview", "")
	}
	defer file.Close()
	thumbnail, timestamp, err := readTaterSeekBIFFrame(file, size, position)
	if err != nil {
		return RespondNotFound(c, "Seek preview", "")
	}
	c.Set(fiber.HeaderContentType, "image/jpeg")
	c.Set(fiber.HeaderCacheControl, "private, no-cache")
	c.Set("X-Thumbnail-Timestamp-Ms", strconv.FormatInt(timestamp, 10))
	return c.Send(thumbnail)
}
