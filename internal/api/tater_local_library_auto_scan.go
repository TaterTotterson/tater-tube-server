package api

import (
	"context"
	"log/slog"
	"reflect"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

// taterLocalLibraryAutomationConfigChanged limits scanner and watcher
// restarts to settings that can actually affect local-library discovery.
// Player heartbeats persist last_seen_at through the shared config manager,
// so treating every config write as a library change creates a scan loop.
func taterLocalLibraryAutomationConfigChanged(oldConfig, newConfig *config.Config) bool {
	if oldConfig == nil || newConfig == nil {
		return true
	}
	return !reflect.DeepEqual(oldConfig.LocalMedia, newConfig.LocalMedia) ||
		oldConfig.Transcoding.FFmpegPath != newConfig.Transcoding.FFmpegPath ||
		oldConfig.Metadata.RootPath != newConfig.Metadata.RootPath
}

const (
	taterLocalLibraryAutoScanStartupDelay = 30 * time.Second
	taterLocalLibraryAutoScanRetryDelay   = time.Minute
	taterLocalLibraryRealtimeRetryDelay   = 5 * time.Second
	taterLocalLibraryScannerIdleDelay     = 24 * time.Hour
)

func taterLocalLibraryAutoScanEnabled(cfg *config.Config) bool {
	return taterLocalMediaEnabled(cfg) &&
		(cfg.LocalMedia.AutoScanEnabled == nil || *cfg.LocalMedia.AutoScanEnabled)
}

func taterLocalLibraryAutoScanInterval(cfg *config.Config) time.Duration {
	minutes := 15
	if cfg != nil && cfg.LocalMedia.AutoScanIntervalMinutes > 0 {
		minutes = cfg.LocalMedia.AutoScanIntervalMinutes
	}
	if minutes < 5 {
		minutes = 5
	}
	if minutes > 1440 {
		minutes = 1440
	}
	return time.Duration(minutes) * time.Minute
}

func taterLocalLibraryFilesChanged(before, after taterLocalLibraryIndex) bool {
	if len(before.Files) != len(after.Files) {
		return true
	}
	for i := range before.Files {
		left := before.Files[i]
		right := after.Files[i]
		if left.Key != right.Key || left.SizeBytes != right.SizeBytes ||
			left.ModifiedUnixNano != right.ModifiedUnixNano {
			return true
		}
	}
	return false
}

func taterLocalLibraryNextScheduledDelay(cfg *config.Config) time.Duration {
	if taterLocalLibraryAutoScanEnabled(cfg) {
		return taterLocalLibraryAutoScanInterval(cfg)
	}
	return taterLocalLibraryScannerIdleDelay
}

// runLocalLibraryScanner owns automatic local-library discovery. It is
// intentionally independent of Tube TV: players and Tube TV both consume the
// resulting index, but neither feature is responsible for keeping it fresh.
func (s *Server) runLocalLibraryScanner(ctx context.Context) {
	timer := time.NewTimer(taterLocalLibraryAutoScanStartupDelay)
	defer timer.Stop()
	pendingRealtime := false
	initialCheck := true

	for {
		configurationCheck := false
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			configurationCheck = initialCheck
			initialCheck = false
		case <-s.localLibraryScanWake:
			configurationCheck = true
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-s.localLibraryRealtimeScanWake:
			pendingRealtime = true
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}

		// Keep wakeups and category IDs pending. Re-read settings after a
		// long playback session before deciding which roots still need work.
		if s.BackgroundPlayback().Wait(ctx) != nil {
			return
		}
		delay := taterLocalLibraryAutoScanRetryDelay
		cfg := s.configManager.GetConfig()
		realtimeScan := pendingRealtime && taterLocalLibraryRealtimeMonitoringEnabled(cfg)
		if pendingRealtime && !realtimeScan {
			_ = s.takeTaterLocalLibraryRealtimeCategories()
			pendingRealtime = false
		}
		if !realtimeScan && !taterLocalLibraryAutoScanEnabled(cfg) &&
			!(configurationCheck && taterLocalLibraryRealtimeMonitoringEnabled(cfg)) {
			timer.Reset(taterLocalLibraryNextScheduledDelay(cfg))
			continue
		}

		interval := taterLocalLibraryAutoScanInterval(cfg)
		previous, previousErr := readTaterLocalLibraryIndex(cfg)
		needsMaintenance, _ := taterLocalLibraryIndexNeedsMaintenance(cfg)
		if !realtimeScan && !needsMaintenance && previousErr == nil &&
			previous.ConfigFingerprint == taterLocalLibraryFingerprint(cfg) && autoArtworkStateCurrent(cfg) {
			age := time.Since(previous.GeneratedAt)
			if age >= 0 && age < interval {
				if taterLocalLibraryAutoScanEnabled(cfg) {
					timer.Reset(interval - age)
				} else {
					timer.Reset(taterLocalLibraryScannerIdleDelay)
				}
				continue
			}
		}

		scanCfg := cfg.DeepCopy()
		message := "Checking for new and changed local media"
		if realtimeScan {
			message = "Applying real-time local library changes"
		}
		if !beginTaterLocalLibraryScan(scanCfg, message) {
			if realtimeScan {
				delay = taterLocalLibraryRealtimeRetryDelay
			}
			timer.Reset(delay)
			continue
		}

		request := taterLocalLibraryScanRequest{Incremental: true, ScrapeMissingArtwork: true}
		if realtimeScan {
			request.CategoryIDs = s.takeTaterLocalLibraryRealtimeCategories()
			request.RefreshMetadata = true
			pendingRealtime = false
		}
		slog.InfoContext(ctx, "Starting automatic local media scan",
			"real_time", realtimeScan, "categories", request.CategoryIDs)
		index, err := runLocalScan(ctx, scanCfg, request, s.BackgroundPlayback())
		if err != nil {
			slog.WarnContext(ctx, "Automatic local media scan failed", "error", err)
			if realtimeScan {
				s.restoreTaterLocalLibraryRealtimeCategories(request.CategoryIDs)
				pendingRealtime = true
			}
			delay = taterLocalLibraryAutoScanRetryDelay
		} else {
			slog.InfoContext(ctx, "Automatic local media scan completed")
			changedKeys := taterMediaMarkerChangedKeys(previous, index)
			if previousErr != nil {
				changedKeys = taterMediaMarkerChangedKeys(taterLocalLibraryIndex{}, index)
			}
			s.queueLocalProcessing(ctx, changedKeys)
			if (s.config == nil || !s.config.Processor) && (previousErr != nil || taterLocalLibraryFilesChanged(previous, index)) {
				// Preserve anything currently on air and extend future programming
				// from the updated index. Replacing the guide here used to make a
				// recovering player jump into a newly randomized episode.
				taterTVRefreshGuideAfterLibraryChange(scanCfg)
			}
			delay = taterLocalLibraryNextScheduledDelay(cfg)
		}
		timer.Reset(delay)
	}
}

// Give the standalone optimizer first access to new and replaced media.
// Markers and previews run after it releases the processing coordinator.
func (s *Server) queueLocalProcessing(ctx context.Context, changed []string) {
	if len(changed) > 0 && s.config != nil && s.config.Processor {
		s.libraryOptimizer.tryAutomatic(ctx)
	}
	s.mediaMarkers.requestFiles(changed)
	s.seekPreviews.request(false, changed)
}
