package api

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
)

func taterSeekPreviewSourceMatches(record database.TaterSeekPreview, media os.FileInfo) bool {
	return media.Mode().IsRegular() && record.SourceSize == media.Size() &&
		record.SourceModifiedNS == media.ModTime().UnixNano()
}

func taterSeekPreviewArchiveMatches(record database.TaterSeekPreview, archive os.FileInfo) bool {
	return archive.Mode().IsRegular() && record.ArchiveSize == archive.Size() &&
		record.ArchiveModifiedNS == archive.ModTime().UnixNano()
}

func prepareTaterSeekPreview(
	ctx context.Context, cfg *config.Config, repo *database.Repository, path string,
) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("preview source is not a regular video file")
	}
	archivePath := taterSeekPreviewPath(path)
	record, found, err := repo.GetTaterSeekPreview(ctx, path)
	if err != nil {
		return false, err
	}
	archive, statErr := os.Lstat(archivePath)
	archiveMatches := found && statErr == nil && taterSeekPreviewArchiveMatches(record, archive)
	if archiveMatches && taterSeekPreviewSourceMatches(record, info) {
		return false, nil
	}
	fingerprint, err := taterMediaSampleFingerprint(path, info.Size())
	if err != nil {
		return false, fmt.Errorf("fingerprint video: %w", err)
	}
	// Keep an archive that moved together with its source, or whose source was
	// touched without changing its fingerprint.
	if statErr == nil && archive.Mode().IsRegular() {
		matches := archiveMatches && record.SourceFingerprint == fingerprint
		if !matches {
			matches, err = repo.HasTaterSeekPreviewIdentity(ctx, fingerprint, archive.Size(), archive.ModTime().UnixNano())
			if err != nil {
				return false, err
			}
		}
		if matches {
			return false, saveTaterSeekPreview(ctx, repo, path, info, archive, fingerprint)
		}
	}
	archive, err = generateTaterSeekPreview(ctx, cfg, path, info, fingerprint)
	if err != nil {
		return false, err
	}
	return true, saveTaterSeekPreview(ctx, repo, path, info, archive, fingerprint)
}

func saveTaterSeekPreview(ctx context.Context, repo *database.Repository, path string, source, archive os.FileInfo, fingerprint string) error {
	return repo.SaveTaterSeekPreview(ctx, path, database.TaterSeekPreview{
		SourceSize: source.Size(), SourceModifiedNS: source.ModTime().UnixNano(), SourceFingerprint: fingerprint,
		ArchiveSize: archive.Size(), ArchiveModifiedNS: archive.ModTime().UnixNano(),
	})
}

func generateTaterSeekPreview(
	ctx context.Context, cfg *config.Config, path string, source os.FileInfo, fingerprint string,
) (os.FileInfo, error) {
	// Check the destination before FFprobe or thumbnail extraction touches the
	// video. Staging beside the destination makes publication an atomic rename.
	staged, err := os.CreateTemp(filepath.Dir(path), ".tater-seek-preview-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("no write access for seek previews: %w", err)
	}
	defer os.Remove(staged.Name())
	defer staged.Close()

	probe, err := taterMediaMarkerProbeFile(ctx, cfg, path)
	if err != nil {
		return nil, err
	}
	duration, _ := strconv.ParseFloat(probe.Format.Duration, 64)
	if !validTaterMediaMarkerDuration(duration) || !taterMediaMarkerHasStream(probe, "video") {
		return nil, fmt.Errorf("video duration is unavailable for seek previews")
	}
	intervalSeconds := float64(taterSeekIntervalMS) / 1000
	expected := math.Ceil(duration / intervalSeconds)
	if expected > taterBIFMaxFrames {
		return nil, fmt.Errorf("video exceeds the seek preview duration limit")
	}
	ffmpeg := effectiveFFmpegPath(cfg.Transcoding.FFmpegPath)
	attempts := [][]string{{"-skip_frame", "nokey"}}
	if hw := taterSeekPreviewHardwareDecodeArgs(cfg.Transcoding); len(hw) > 0 {
		attempts = append(attempts, hw)
	}
	attempts = append(attempts, nil)
	for _, attempt := range attempts {
		err = extractTaterSeekPreview(ctx, ffmpeg, path, attempt, int(expected), staged)
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	currentFingerprint, err := taterMediaSampleFingerprint(path, source.Size())
	if err != nil {
		return nil, fmt.Errorf("verify preview source: %w", err)
	}
	current, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(source, current) || source.Size() != current.Size() ||
		!source.ModTime().Equal(current.ModTime()) || currentFingerprint != fingerprint {
		return nil, fmt.Errorf("video changed while generating seek previews")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := staged.Chmod(0644); err != nil {
		return nil, err
	}
	if err := staged.Sync(); err != nil {
		return nil, err
	}
	if err := staged.Close(); err != nil {
		return nil, err
	}
	destination := taterSeekPreviewPath(path)
	if err := os.Rename(staged.Name(), destination); err != nil {
		return nil, err
	}
	return os.Lstat(destination)
}

func taterSeekPreviewHardwareDecodeArgs(cfg config.TranscodingConfig) []string {
	accel := strings.ToLower(strings.TrimSpace(cfg.HardwareAcceleration))
	switch accel {
	case "nvenc":
		accel = "cuda"
	case "videotoolbox", "qsv", "vaapi", "auto":
	default:
		return nil
	}
	args := []string{"-hwaccel", accel}
	device := strings.TrimSpace(cfg.HardwareDevice)
	if device != "" && (accel == "cuda" || accel == "qsv" || accel == "vaapi") {
		args = append(args, "-hwaccel_device", device)
	}
	return args
}

func extractTaterSeekPreview(
	ctx context.Context, ffmpeg, path string, inputArgs []string, expected int, staged *os.File,
) error {
	work, err := os.MkdirTemp("", "tater-seek-frames-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	interval := strconv.Itoa(taterSeekIntervalMS / 1000)
	// Fit the display aspect ratio into a 320px square, including anamorphic sources.
	// Explicit dimensions also work with older FFmpeg builds without scale's reset_sar option.
	filter := "fps=1/" + interval + ":start_time=0:round=up:eof_action=pass," +
		"scale=w='max(2,trunc(min(320,320*dar)/2)*2)':h='max(2,trunc(min(320,320/dar)/2)*2)',setsar=1"
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-threads", "2"}
	args = append(args, inputArgs...)
	args = append(args, "-i", path, "-map", "0:V:0", "-an", "-sn", "-dn", "-filter_threads", "2",
		"-vf", filter, "-c:v", "mjpeg", "-threads", "1", "-q:v", "5", "-pix_fmt", "yuvj420p",
		"-fps_mode", "passthrough", "-frames:v", strconv.Itoa(expected), filepath.Join(work, "%08d.jpg"))
	if output, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("FFmpeg seek preview extraction failed: %s", conciseUpscalingProbeError(fmt.Errorf("%w %s", err, strings.TrimSpace(string(output)))))
	}
	files, err := filepath.Glob(filepath.Join(work, "*.jpg"))
	if err != nil {
		return err
	}
	if len(files) == 0 || len(files) < expected-1 {
		return fmt.Errorf("seek preview timeline is incomplete (%d of %d thumbnails)", len(files), expected)
	}
	if err := staged.Truncate(0); err != nil {
		return err
	}
	if _, err := staged.Seek(0, 0); err != nil {
		return err
	}
	return writeTaterSeekBIF(ctx, staged, files)
}
