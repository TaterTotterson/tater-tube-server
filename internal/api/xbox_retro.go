package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

type xboxMediaBrowseRow struct {
	Title           string  `json:"title"`
	Artist          string  `json:"artist,omitempty"`
	MediaType       string  `json:"mediaType,omitempty"`
	CategoryID      string  `json:"categoryId,omitempty"`
	SourceIndex     int     `json:"sourceIndex,omitempty"`
	Path            string  `json:"path,omitempty"`
	StreamURL       string  `json:"streamUrl,omitempty"`
	Poster          string  `json:"poster,omitempty"`
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
	ViewOffsetSec   float64 `json:"viewOffsetSeconds,omitempty"`
}

func xboxMediaBrowseRows(cfg *config.Config, items []taterUsenetItem) []xboxMediaBrowseRow {
	rows := make([]xboxMediaBrowseRow, 0, len(items))
	var indexedDurations map[string]float64
	for _, item := range items {
		poster := item.Poster
		if poster == "" && strings.HasPrefix(item.CategoryID, "local:") && item.Path != "" {
			kind := "poster"
			switch item.MediaType {
			case "show":
				kind = "series-poster"
			case "season":
				kind = "season-poster"
			case "episode":
				kind = "episode-still"
			}
			// Retro loads the selected row's artwork separately. Let that
			// request find the file and apply the existing poster fallback.
			poster = taterPlayerLocalArtworkURLForKind("", "", item.CategoryID, item.SourceIndex, item.Path, kind)
		}
		if item.DurationSeconds <= 0 && item.StreamURL != "" &&
			strings.HasPrefix(item.CategoryID, "local:") && item.Path != "" {
			if indexedDurations == nil {
				indexedDurations = make(map[string]float64)
				if index, ok := taterFreshLocalLibraryIndex(cfg); ok {
					for _, file := range index.Files {
						indexedDurations[file.Key] = file.DurationSeconds
					}
				}
			}
			key := taterLocalLibraryFileKey(taterRawLocalCategoryID(item.CategoryID), item.SourceIndex, item.Path)
			attachTaterDuration(&item, indexedDurations[key])
		}
		rows = append(rows, xboxMediaBrowseRow{
			Title: item.Title, Artist: item.Artist, MediaType: item.MediaType,
			CategoryID: item.CategoryID, SourceIndex: item.SourceIndex, Path: item.Path,
			StreamURL: item.StreamURL, Poster: poster,
			DurationSeconds: item.DurationSeconds, ViewOffsetSec: item.ViewOffsetSec,
		})
	}
	return rows
}

// A separate opt-in format for the native nxdk player. The xbox_480p
// H.264 preset remains available to XBMC. AVI is streamed without seeking.
const xboxRetroFormat = "xbox-avi-v1"
const xboxAudioFormat = "xbox-pcm-v1"
const xboxDVDStandard = "xbox-dvd-4x3-v1"
const xboxDVDWide = "xbox-dvd-16x9-v1"
const xboxXvidStandard = "xbox-xvid-4x3-v1"
const xboxXvidWide = "xbox-xvid-16x9-v1"

func xboxVideoFormat(quality, display, codec string) string {
	if quality != "dvd" {
		return xboxRetroFormat
	}
	if codec == "mpeg4" {
		if display == "wide" {
			return xboxXvidWide
		}
		return xboxXvidStandard
	}
	if display == "wide" {
		return xboxDVDWide
	}
	return xboxDVDStandard
}

func xboxVideoCodec(format string) string {
	switch format {
	case xboxDVDStandard, xboxDVDWide:
		return "mjpeg"
	case xboxXvidStandard, xboxXvidWide:
		return "mpeg4"
	default:
		return "rawvideo"
	}
}

func xboxArgs(input string, start, duration float64, format string) []string {
	return xboxArgsWithToneMap(input, start, duration, format, "", "")
}

func xboxArgsWithToneMap(input string, start, duration float64, format, sourceRange, toneMapFilter string) []string {
	music := format == xboxAudioFormat
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if start > 0 && start < 86400 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	if input == "pipe:0" {
		// The public playlist handler has already fetched and validated the source.
		args = append(args, "-protocol_whitelist", "pipe", "-f", "mov")
	}
	args = append(args, "-i", input)
	if duration > 0 {
		args = append(args, "-t", strconv.FormatFloat(duration, 'f', 3, 64))
	}
	if music {
		args = append(args, "-vn", "-map", "0:a:0")
	} else {
		width, height, sarNum, sarDen, fps := 320, 240, 1, 1, 24
		codec, pixelFormat := xboxVideoCodec(format), "rgb555le"
		switch format {
		case xboxDVDStandard, xboxXvidStandard:
			width, height, sarNum, sarDen = 720, 480, 8, 9
		case xboxDVDWide, xboxXvidWide:
			width, height, sarNum, sarDen = 720, 480, 32, 27
		}
		if codec == "mjpeg" {
			// Keep each DVD frame within the original Xbox's decode budget.
			pixelFormat, fps = "yuvj420p", 15
		} else if codec == "mpeg4" {
			pixelFormat = "yuv420p"
		}
		// Fit the input display aspect into the output pixel shape before padding.
		// Use scale expressions so FFmpeg builds without reset_sar work too.
		filters := fmt.Sprintf(
			"fps=%d,scale=w='max(2,trunc(min(%d,%d*dar*%d/%d)/2)*2)':h='max(2,trunc(min(%d,%d*%d/%d/dar)/2)*2)',pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=%d/%d,format=%s",
			fps, width, height, sarDen, sarNum, height, width, sarNum, sarDen, width, height, sarNum, sarDen, pixelFormat)
		filters = appendTaterToneMapFilter(filters, sourceRange, "sdr", toneMapFilter)
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-vf", filters, "-c:v", codec, "-threads:v", "1")
		if toneMapFilter != "" {
			args = append(args, "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709")
			if codec == "mjpeg" {
				args = append(args, "-color_range", "pc")
			} else {
				args = append(args, "-color_range", "tv")
			}
		}
		if codec == "mjpeg" {
			args = append(args, "-q:v", "5")
		} else if codec == "mpeg4" {
			// Single-direction prediction keeps frame delivery in playback order.
			args = append(args, "-vtag", "XVID", "-bf", "0", "-g", "24",
				"-b:v", "1600k", "-maxrate", "2000k", "-bufsize", "2000k")
		}
	}
	args = append(args, "-sn", "-dn", "-map_metadata", "-1", "-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", "-f")
	if music {
		args = append(args, "s16le")
	} else {
		args = append(args, "avi")
	}
	return append(args, "pipe:1")
}

func xboxToneMapPlan(ctx context.Context, ffmpeg, path string) (string, string, error) {
	cfg := &config.Config{Transcoding: config.TranscodingConfig{FFmpegPath: ffmpeg}}
	info, err := probeTaterPlaybackMediaCached(ctx, cfg, path)
	if err != nil {
		return "", "", fmt.Errorf("inspect source video range: %w", err)
	}
	sourceRange := cleanTaterVideoRange(info.VideoRange)
	if sourceRange == "" || sourceRange == "sdr" {
		return "", "", nil
	}
	filter := taterToneMapFilterForFFmpeg(ctx, ffmpeg, sourceRange)
	if filter == "" || sourceRange == "dolby_vision" && filter != "tonemapx" && info.DolbyVisionCompatibilityID != 1 {
		return "", "", fmt.Errorf("HDR-to-SDR conversion is unavailable for %s with the configured FFmpeg", sourceRange)
	}
	return sourceRange, filter, nil
}

func xboxLocal(w http.ResponseWriter, r *http.Request, ffmpeg, path, format string) {
	start, _ := strconv.ParseUint(r.URL.Query().Get("retro_start"), 10, 32)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sourceRange, toneMapFilter := "", ""
	if format != xboxAudioFormat {
		var err error
		sourceRange, toneMapFilter, err = xboxToneMapPlan(ctx, ffmpeg, path)
		if err != nil {
			slog.WarnContext(ctx, "Xbox video color conversion unavailable", "error", err)
			http.Error(w, "Unable to prepare video color conversion", http.StatusServiceUnavailable)
			return
		}
	}
	cmd := exec.CommandContext(ctx, ffmpeg, xboxArgsWithToneMap(path, float64(start), 0, format, sourceRange, toneMapFilter)...)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "FFmpeg is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer cmd.Wait()
	var buf [32768]byte
	n, err := out.Read(buf[:])
	if n == 0 || err != nil {
		cancel()
		http.Error(w, "Unable to convert this file", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "video/x-msvideo")
	w.Header().Set("X-Tater-Output", format)
	if format == xboxAudioFormat {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if _, err := w.Write(buf[:n]); err == nil {
		_, _ = io.Copy(w, out)
	}
	cancel()
}

type xboxPublicStream struct {
	io.ReadCloser
	source *publicReader
	cmd    *exec.Cmd
}

func (s *xboxPublicStream) Close() error {
	_ = s.source.Close()
	err := s.ReadCloser.Close()
	_ = s.cmd.Wait()
	return err
}
func xboxPublic(ctx context.Context, ffmpeg string, source *publicReader, format string) (*xboxPublicStream, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, xboxArgs("pipe:0", 0, 0, format)...)
	cmd.Stdin = source
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = source.Close()
		return nil, err
	}
	return &xboxPublicStream{out, source, cmd}, nil
}
