package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
)

const taterSeekPreviewPoll = time.Second

type taterSeekPreviewStatus struct {
	Enabled     bool   `json:"enabled"`
	Running     bool   `json:"running"`
	State       string `json:"state"`
	Message     string `json:"message"`
	CurrentFile string `json:"current_file,omitempty"`
	Total       int    `json:"total"`
	Checked     int    `json:"checked"`
	Created     int    `json:"created"`
	Reused      int    `json:"reused"`
	Failed      int    `json:"failed"`
	LastError   string `json:"last_error,omitempty"`
}

type taterSeekPreviewService struct {
	server *Server
	wake   chan struct{}

	mu     sync.Mutex
	status taterSeekPreviewStatus
	all    bool
	keys   map[string]struct{}
	cancel context.CancelFunc
}

func newTaterSeekPreviewService(server *Server) *taterSeekPreviewService {
	return &taterSeekPreviewService{server: server, wake: make(chan struct{}, 1), keys: map[string]struct{}{}}
}

func taterSeekPreviewsEnabled(cfg *config.Config) bool {
	return cfg != nil && cfg.SeekPreviews.Enabled && taterLocalMediaEnabled(cfg)
}

func (service *taterSeekPreviewService) snapshot() taterSeekPreviewStatus {
	service.mu.Lock()
	status := service.status
	service.mu.Unlock()
	status.Enabled = taterSeekPreviewsEnabled(service.server.configManager.GetConfig())
	if !status.Enabled {
		status.Running = false
		status.State = "disabled"
		status.Message = "Automatic seek previews are off"
		status.CurrentFile = ""
		status.Total = status.Checked
	} else if status.State == "" {
		status.State = "idle"
		status.Message = "Waiting for the local library"
	}
	return status
}

func (service *taterSeekPreviewService) request(all bool, keys []string) {
	if service == nil || (!all && len(keys) == 0) || !taterSeekPreviewsEnabled(service.server.configManager.GetConfig()) {
		return
	}
	service.mu.Lock()
	service.all = service.all || all
	if !service.all {
		for _, key := range keys {
			service.keys[key] = struct{}{}
		}
	}
	service.mu.Unlock()
	select {
	case service.wake <- struct{}{}:
	default:
	}
}

func (service *taterSeekPreviewService) cancelCurrent() {
	service.mu.Lock()
	defer service.mu.Unlock()
	if service.cancel != nil {
		service.cancel()
	}
}

func (service *taterSeekPreviewService) configChanged(cfg *config.Config) {
	if taterSeekPreviewsEnabled(cfg) {
		service.request(true, nil)
		return
	}
	service.mu.Lock()
	if service.cancel != nil {
		service.cancel()
	}
	service.mu.Unlock()
}

func (service *taterSeekPreviewService) run(ctx context.Context) {
	service.request(true, nil)
	for {
		select {
		case <-ctx.Done():
			return
		case <-service.wake:
		}
		service.mu.Lock()
		cfg := service.server.configManager.GetConfig()
		all, keys := service.all, service.keys
		service.all, service.keys = false, map[string]struct{}{}
		if !taterSeekPreviewsEnabled(cfg) || (!all && len(keys) == 0) {
			service.mu.Unlock()
			continue
		}
		scanCtx, cancel := context.WithCancel(ctx)
		service.cancel = cancel
		service.status = taterSeekPreviewStatus{Running: true, State: "scanning", Message: "Checking the local library"}
		service.mu.Unlock()
		service.scan(scanCtx, cfg, all, keys)
		cancel()
		service.mu.Lock()
		service.cancel = nil
		service.status.Running = false
		service.status.CurrentFile = ""
		service.mu.Unlock()
	}
}

func (service *taterSeekPreviewService) setStage(state, message, current string) {
	service.mu.Lock()
	service.status.State, service.status.Message, service.status.CurrentFile = state, message, current
	service.mu.Unlock()
}

func (service *taterSeekPreviewService) scan(ctx context.Context, cfg *config.Config, all bool, keys map[string]struct{}) {
	if service.server.queueRepo == nil {
		service.setStage("error", "The seek preview database is unavailable", "")
		return
	}
	index, err := readTaterLocalLibraryIndex(cfg)
	if err != nil {
		service.setStage("idle", "Scan the local library to find videos for seek previews", "")
		return
	}
	batch := taterMediaMarkerBatch(index, all, keys)
	batch.Files = slices.DeleteFunc(batch.Files, func(file taterLocalLibraryFileIndex) bool {
		return !libraryProcessingAllowed(cfg, file.CategoryID, "seek_previews")
	})
	service.mu.Lock()
	service.status.Total = len(batch.Files)
	service.mu.Unlock()
	for _, file := range batch.Files {
		if ctx.Err() != nil {
			return
		}
		path, err := taterMediaMarkerAbsolutePath(cfg, file)
		created := false
		if err == nil {
			initial, _ := os.Stat(path)
			created, err = service.process(ctx, cfg, path)
			if err != nil && ctx.Err() == nil && initial != nil {
				service.server.recordLibraryCleanupFailure(cfg, file, path, "Seek Previews", err.Error(), initial)
			}
		}
		if ctx.Err() != nil {
			return
		}
		service.mu.Lock()
		service.status.Checked++
		switch {
		case err != nil:
			service.status.Failed++
			service.status.LastError = fmt.Sprintf("%s: %s", filepath.Base(file.Path), err)
		case created:
			service.status.Created++
		default:
			service.status.Reused++
		}
		service.mu.Unlock()
	}
	if service.snapshot().Failed > 0 {
		service.setStage("warning", "Finished checking seek previews with some files skipped", "")
	} else {
		service.setStage("idle", "Seek previews are up to date", "")
	}
}

func (service *taterSeekPreviewService) playbackActive() bool {
	return service.server.processingPlaybackActive()
}

func (service *taterSeekPreviewService) process(ctx context.Context, cfg *config.Config, path string) (bool, error) {
	ticker := time.NewTicker(taterSeekPreviewPoll)
	defer ticker.Stop()
	coordinator := service.server.processingCoordinator
	for ctx.Err() == nil {
		jobCtx, cancel := context.WithCancel(ctx)
		state := ""
		switch {
		case service.server.processingQueuePaused():
			state = "The Processor queue is paused"
		case service.playbackActive():
			state = "Paused for playback"
		case service.server.mediaMarkers != nil && service.server.mediaMarkers.snapshot().Running:
			state = "Waiting for Breaks & Credits"
		case !coordinator.tryStartSeekPreview(cancel):
			state = "Waiting for library processing"
		}
		if state == "" {
			service.setStage("scanning", "Checking video for seek previews", filepath.Base(path))
			created, err := service.runJob(jobCtx, cfg, path, cancel)
			interrupted := jobCtx.Err() != nil
			cancel()
			coordinator.finishSeekPreview()
			if !interrupted || err == nil {
				return created, err
			}
		} else {
			cancel()
			service.setStage("waiting", state, "")
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
		}
	}
	return false, ctx.Err()
}

func (service *taterSeekPreviewService) runJob(
	ctx context.Context, cfg *config.Config, path string, cancel context.CancelFunc,
) (bool, error) {
	// Playback can start during extraction. Stop the current FFmpeg process
	// and let the queue try the same video when the player is idle again.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(taterSeekPreviewPoll)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if service.playbackActive() {
					cancel()
					return
				}
			}
		}
	}()
	workCtx, finish := context.WithTimeout(ctx, 20*time.Minute)
	defer finish()
	return prepareTaterSeekPreview(workCtx, cfg, service.server.queueRepo, path)
}

func (s *Server) handleTaterSeekPreviewStatus(c *fiber.Ctx) error {
	if s.seekPreviews == nil {
		return RespondServiceUnavailable(c, "Seek preview service unavailable", "SEEK_PREVIEWS_UNAVAILABLE")
	}
	return RespondSuccess(c, s.seekPreviews.snapshot())
}

func (s *Server) handleTaterSeekPreviewScan(c *fiber.Ctx) error {
	if s.seekPreviews == nil {
		return RespondServiceUnavailable(c, "Seek preview service unavailable", "SEEK_PREVIEWS_UNAVAILABLE")
	}
	if !taterSeekPreviewsEnabled(s.configManager.GetConfig()) {
		return RespondConflict(c, "Seek previews are disabled", "Enable Seek Previews for your local library first")
	}
	s.seekPreviews.request(true, nil)
	return RespondSuccess(c, s.seekPreviews.snapshot())
}
