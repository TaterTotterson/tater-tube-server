package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
)

// Offline media is prepared as a complete, seekable file. Live playback streams
// have no final length and cannot safely be used for capacity checks or resume.
type offlineMediaJob struct {
	owners                 map[string]bool
	file, partial, profile string
	state, failure         string
	started                time.Time
}

type offlineMediaRequest struct {
	CategoryID string `json:"categoryId"`
	Source     int    `json:"source"`
	Path       string `json:"path"`
	Profile    string `json:"profile"`
}

func offlineMediaExtension(profile string) string {
	switch profile {
	case "xbox", "xbox360":
		return ".avi"
	case "switch", "desktop":
		return ".mp4"
	default:
		return ""
	}
}

func offlineMediaKey(path, profile string, info os.FileInfo) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d", path, profile, info.Size(), info.ModTime().UnixNano())))
	return hex.EncodeToString(sum[:])
}

func (s *Server) offlineMediaOwner(c *fiber.Ctx) (*config.Config, string, bool) {
	cfg, token, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil, "", false
	}
	player, ok := findTaterPlayerByToken(cfg, token)
	if !ok {
		_ = RespondUnauthorized(c, "Pair player", "")
		return nil, "", false
	}
	return cfg, player.ID, true
}

func (s *Server) offlineMediaDir() string {
	if s.config != nil && s.config.DataDir != "" {
		return filepath.Join(s.config.DataDir, "offline-media")
	}
	return ""
}

func (s *Server) handleOfflineMediaPrepare(c *fiber.Ctx) error {
	cfg, owner, ok := s.offlineMediaOwner(c)
	if !ok {
		return nil
	}
	if len(c.Body()) > 4096 || !c.Is("json") {
		return RespondBadRequest(c, "Invalid offline media request", "")
	}
	var request offlineMediaRequest
	if c.BodyParser(&request) != nil || offlineMediaExtension(request.Profile) == "" {
		return RespondBadRequest(c, "Select a supported offline video profile", "")
	}
	if !strings.HasPrefix(request.CategoryID, "local:") || request.Path == "" || !taterLocalMediaEnabled(cfg) {
		return RespondBadRequest(c, "Select a local movie or episode", "")
	}
	cat, ok := taterLocalMediaCategory(cfg, strings.TrimPrefix(request.CategoryID, "local:"))
	if !ok || cat.LibraryType != "movies" && cat.LibraryType != "tv" {
		return RespondBadRequest(c, "Select a local movie or episode", "")
	}
	roots := taterLocalMediaCategoryPaths(cat)
	if request.Source < 0 || request.Source >= len(roots) {
		return RespondBadRequest(c, "Invalid media source", "")
	}
	path, err := safeLocalPath(roots[request.Source], request.Path)
	if err != nil || !isLocalStreamExtension(filepath.Ext(path)) {
		return RespondBadRequest(c, "Invalid media path", "")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return RespondBadRequest(c, "Media file is unavailable", "")
	}
	dir := s.offlineMediaDir()
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return RespondServiceUnavailable(c, "Offline preparation storage is unavailable", "")
	}
	id := offlineMediaKey(path, request.Profile, info)
	file := filepath.Join(dir, id+offlineMediaExtension(request.Profile))
	s.offlineMediaMu.Lock()
	if s.offlineMediaJobs == nil {
		s.offlineMediaJobs = make(map[string]*offlineMediaJob)
	}
	job := s.offlineMediaJobs[id]
	missingReadyFile := false
	if job != nil && job.state == "ready" {
		ready, statErr := os.Stat(file)
		missingReadyFile = statErr != nil || !ready.Mode().IsRegular() || ready.Size() == 0
	}
	if job == nil || job.state == "failed" || missingReadyFile {
		job = &offlineMediaJob{owners: map[string]bool{owner: true}, file: file, partial: file + ".part", profile: request.Profile,
			state: "preparing", started: time.Now()}
		if ready, statErr := os.Stat(file); statErr == nil && ready.Mode().IsRegular() && ready.Size() > 0 {
			job.state = "ready"
		} else {
			go s.prepareOfflineMedia(job, cfg, path)
		}
		s.offlineMediaJobs[id] = job
	}
	// Each player must request a source before it can fetch the shared asset.
	job.owners[owner] = true
	view := s.offlineMediaView(id, job)
	s.offlineMediaMu.Unlock()
	return RespondSuccess(c, view)
}

func (s *Server) prepareOfflineMedia(job *offlineMediaJob, cfg *config.Config, source string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
	defer cancel()
	_ = os.Remove(job.partial)
	ffmpeg := effectiveFFmpegPath(cfg.Transcoding.FFmpegPath)
	var args []string
	if job.profile == "xbox" || job.profile == "xbox360" {
		sourceRange, toneMap, err := xboxToneMapPlan(ctx, ffmpeg, source)
		if err != nil {
			s.finishOfflineMedia(job, err)
			return
		}
		format := xboxXvidWide
		args = xboxArgsWithToneMap(source, 0, 0, format, sourceRange, toneMap)
		// xboxArgs emits a streaming AVI. A normal file output lets FFmpeg write
		// the index needed for offline seeks.
		args[len(args)-1] = job.partial
	} else {
		sourceRange, toneMap, err := xboxToneMapPlan(ctx, ffmpeg, source)
		if err != nil {
			s.finishOfflineMedia(job, err)
			return
		}
		filter := "scale=w='min(1280,trunc(iw/2)*2)':h='min(720,trunc(ih/2)*2)':force_original_aspect_ratio=decrease,setsar=1,format=yuv420p"
		if toneMap != "" {
			filter = appendTaterToneMapFilter(filter, sourceRange, "sdr", toneMap)
		}
		args = []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-i", source,
			"-map", "0:v:0", "-map", "0:a:0?", "-vf", filter,
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-b:a", "160k", "-ac", "2", "-sn", "-dn", "-movflags", "+faststart",
			"-f", "mp4", job.partial}
	}
	args = append([]string{"-y"}, args...)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(job.partial)
		s.finishOfflineMedia(job, fmt.Errorf("video conversion failed: %s", strings.TrimSpace(string(output))))
		return
	}
	if info, err := os.Stat(job.partial); err != nil || info.Size() == 0 {
		s.finishOfflineMedia(job, fmt.Errorf("video conversion produced no file"))
		return
	}
	if err := os.Rename(job.partial, job.file); err != nil {
		s.finishOfflineMedia(job, err)
		return
	}
	s.finishOfflineMedia(job, nil)
}

func (s *Server) finishOfflineMedia(job *offlineMediaJob, err error) {
	s.offlineMediaMu.Lock()
	defer s.offlineMediaMu.Unlock()
	if err != nil {
		job.state, job.failure = "failed", err.Error()
	} else {
		job.state = "ready"
	}
}

func (s *Server) offlineMediaView(id string, job *offlineMediaJob) fiber.Map {
	view := fiber.Map{"id": id, "state": job.state, "profile": job.profile,
		"fileUrl": "/api/v1/player/offline/media/" + id + "/file"}
	if job.failure != "" {
		view["error"] = job.failure
	}
	path := job.partial
	if job.state == "ready" {
		path = job.file
	}
	if info, err := os.Stat(path); err == nil {
		view["bytes"] = info.Size()
		if job.state == "ready" {
			view["size"] = info.Size()
		}
	}
	return view
}

func (s *Server) offlineMediaJobForPlayer(c *fiber.Ctx) (*offlineMediaJob, bool) {
	_, owner, ok := s.offlineMediaOwner(c)
	if !ok {
		return nil, false
	}
	id := c.Params("id")
	s.offlineMediaMu.Lock()
	job := s.offlineMediaJobs[id]
	if job != nil && !job.owners[owner] {
		job = nil
	}
	s.offlineMediaMu.Unlock()
	if job == nil {
		_ = RespondNotFound(c, "Offline video not found", "")
		return nil, false
	}
	return job, true
}

func (s *Server) handleOfflineMediaStatus(c *fiber.Ctx) error {
	job, ok := s.offlineMediaJobForPlayer(c)
	if !ok {
		return nil
	}
	s.offlineMediaMu.Lock()
	view := s.offlineMediaView(c.Params("id"), job)
	s.offlineMediaMu.Unlock()
	return RespondSuccess(c, view)
}

func (s *Server) handleOfflineMediaFile(c *fiber.Ctx) error {
	job, ok := s.offlineMediaJobForPlayer(c)
	if !ok {
		return nil
	}
	s.offlineMediaMu.Lock()
	ready, filePath, profile := job.state == "ready", job.file, job.profile
	s.offlineMediaMu.Unlock()
	if !ready {
		return RespondServiceUnavailable(c, "Offline video is still being prepared", "")
	}
	file, err := os.Open(filePath)
	if err != nil {
		return RespondServiceUnavailable(c, "Offline video is unavailable", "")
	}
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		file.Close()
		return RespondServiceUnavailable(c, "Offline video is unavailable", "")
	}
	start, end := int64(0), info.Size()-1
	if header := c.Get("Range"); header != "" {
		var valid bool
		start, end, valid = offlineMediaRange(header, info.Size())
		if !valid {
			file.Close()
			c.Set("Content-Range", fmt.Sprintf("bytes */%d", info.Size()))
			return c.SendStatus(fiber.StatusRequestedRangeNotSatisfiable)
		}
		c.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, info.Size()))
		c.Status(fiber.StatusPartialContent)
	}
	c.Set("Accept-Ranges", "bytes")
	c.Set("Cache-Control", "private, no-store")
	if profile == "xbox" || profile == "xbox360" {
		c.Set("Content-Type", "video/x-msvideo")
	} else {
		c.Set("Content-Type", "video/mp4")
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		file.Close()
		return RespondInternalError(c, "Could not read offline video", "")
	}
	return c.SendStream(struct {
		io.Reader
		io.Closer
	}{io.LimitReader(file, end-start+1), file}, int(end-start+1))
}

func offlineMediaRange(header string, size int64) (int64, int64, bool) {
	if !strings.HasPrefix(header, "bytes=") || strings.Contains(header, ",") || size <= 0 {
		return 0, 0, false
	}
	parts := strings.SplitN(strings.TrimPrefix(header, "bytes="), "-", 2)
	if len(parts) != 2 || parts[0] == "" {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}
