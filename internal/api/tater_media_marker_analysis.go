package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

const (
	taterMarkerSeekPadding       = 2.0
	taterMarkerMaxBreakWindows   = 48
	taterMarkerWindowOverhead    = 5.0 // Allow for FFmpeg startup and decoding from the preceding keyframe.
	taterMarkerMaxWindowFraction = 0.6
	taterMarkerMaxOutputLine     = 4096
	taterMarkerMaxEventBytes     = 2 * 1024 * 1024
)

var errTaterMarkerNeedsSequentialScan = errors.New("targeted marker scan could not cover the requested interval")
var errTaterMarkerHardwareDecode = errors.New("hardware marker decode failed")

type taterMediaMarkerPass struct {
	Video, Audio bool
	Start, End   float64 // End is zero for the unbounded sequential fallback.
}

type taterMediaMarkerIntervals struct {
	Black, Silence []taterMediaMarkerInterval
}

func validTaterMediaMarkerDuration(duration float64) bool {
	return duration > 0 && !math.IsInf(duration, 0)
}

func analyzeTaterMediaMarkers(
	ctx context.Context, cfg *config.Config, path string, probe taterMediaMarkerProbe, duration float64,
) ([]taterMediaMarker, *taterMediaMarker, error) {
	hasAudio := taterMediaMarkerHasStream(probe, "audio")
	findBreaks := hasAudio && duration >= taterMediaMarkerMinBreakRuntime
	chapter := taterChapterCreditsMarker(probe.Chapters, duration)
	if chapter != nil && !findBreaks && validTaterMediaMarkerDuration(duration) && taterMediaMarkerHasStream(probe, "video") {
		return []taterMediaMarker{}, chapter, nil
	}

	ffmpeg := effectiveFFmpegPath(cfg.Transcoding.FFmpegPath)
	decoder := taterBackgroundVideoDecodeArgs(cfg.Transcoding)
	run := func(pass taterMediaMarkerPass) (taterMediaMarkerIntervals, error) {
		if !pass.Video || len(decoder) == 0 {
			return runTaterMediaMarkerFFmpeg(ctx, ffmpeg, path, pass, nil)
		}
		intervals, err := runTaterMediaMarkerFFmpeg(ctx, ffmpeg, path, pass, decoder)
		if !errors.Is(err, errTaterMarkerHardwareDecode) || ctx.Err() != nil {
			return intervals, err
		}
		// An unsupported decoder or filter can fall back once per file.
		decoder = nil
		return runTaterMediaMarkerFFmpeg(ctx, ffmpeg, path, pass, nil)
	}

	// Restrict timestamp-based seeks to indexed formats with a known timeline.
	// Keep the sequential scan for sources with missing or unusual timestamps.
	start, startErr := strconv.ParseFloat(probe.Format.StartTime, 64)
	probeDuration, durationErr := strconv.ParseFloat(probe.Format.Duration, 64)
	indexed := strings.HasPrefix(probe.Format.Name, "matroska,") || strings.HasPrefix(probe.Format.Name, "mov,")
	if indexed && startErr == nil && math.Abs(start) <= 1 && durationErr == nil && validTaterMediaMarkerDuration(probeDuration) &&
		taterMediaMarkerHasStream(probe, "video") {
		breaks, credits, err := scanTaterMediaMarkerWindows(run, duration, hasAudio, chapter, findBreaks)
		if !errors.Is(err, errTaterMarkerNeedsSequentialScan) {
			return breaks, credits, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	intervals, err := run(taterMediaMarkerPass{Video: true, Audio: hasAudio})
	if err != nil {
		return nil, nil, err
	}
	credits := detectTaterCredits(probe.Chapters, intervals.Black, intervals.Silence, duration)
	return detectTaterCommercialBreaks(intervals.Black, intervals.Silence, duration, credits), credits, nil
}

func taterBackgroundVideoDecodeArgs(cfg config.TranscodingConfig) []string {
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

func scanTaterMediaMarkerWindows(
	run func(taterMediaMarkerPass) (taterMediaMarkerIntervals, error),
	duration float64, hasAudio bool, credits *taterMediaMarker, findBreaks bool,
) ([]taterMediaMarker, *taterMediaMarker, error) {
	tailStart := max(0, duration-taterMediaMarkerCreditsWindow(duration)-taterMarkerSeekPadding)
	var silence []taterMediaMarkerInterval
	var windows []taterMediaMarkerInterval
	if findBreaks {
		intervals, err := run(taterMediaMarkerPass{Audio: true, End: duration})
		if err != nil {
			return nil, nil, err
		}
		silence = intervals.Silence
		windows = taterMediaMarkerBreakWindows(silence, duration, credits)
		budget := duration * taterMarkerMaxWindowFraction
		if credits == nil {
			budget -= duration - tailStart
		}
		if len(windows) > taterMarkerMaxBreakWindows || taterMediaMarkerWindowCost(windows) > budget {
			return nil, nil, errTaterMarkerNeedsSequentialScan
		}
	}

	if credits == nil {
		// Short clips already inside the credits window gain nothing from seeking.
		if tailStart == 0 {
			return nil, nil, errTaterMarkerNeedsSequentialScan
		}
		tail, err := run(taterMediaMarkerPass{Video: true, Audio: hasAudio && !findBreaks, Start: tailStart, End: duration})
		if err != nil {
			return nil, nil, err
		}
		if !findBreaks {
			silence = tail.Silence
		}
		credits = detectTaterCredits(nil, tail.Black, silence, duration)
		if findBreaks && credits != nil {
			windows = taterMediaMarkerBreakWindows(silence, duration, credits)
		}
	}

	var black []taterMediaMarkerInterval
	for _, window := range windows {
		intervals, err := run(taterMediaMarkerPass{Video: true, Start: window.Start, End: window.End})
		if err != nil {
			return nil, nil, err
		}
		black = append(black, intervals.Black...)
	}
	return detectTaterCommercialBreaks(black, silence, duration, credits), credits, nil
}

func taterMediaMarkerBreakWindows(
	silence []taterMediaMarkerInterval, duration float64, credits *taterMediaMarker,
) []taterMediaMarkerInterval {
	first, last := taterMediaMarkerBreakBounds(duration, credits)
	if last < first {
		return nil
	}
	// A qualifying dark interval can extend up to its maximum length beyond
	// a silence endpoint. Extra padding keeps those intervals away from the cut.
	const padding = taterMediaMarkerMaxBreakLength + taterMediaMarkerSilenceTolerance + taterMarkerSeekPadding
	var windows []taterMediaMarkerInterval
	for _, quiet := range silence {
		start := max(first-padding, quiet.Start-padding)
		end := min(last+padding, quiet.End+padding)
		if start >= end {
			continue
		}
		if len(windows) > 0 && start <= windows[len(windows)-1].End+taterMarkerWindowOverhead {
			windows[len(windows)-1].End = max(end, windows[len(windows)-1].End)
			continue
		}
		windows = append(windows, taterMediaMarkerInterval{Start: start, End: end})
	}
	return windows
}

func taterMediaMarkerWindowCost(windows []taterMediaMarkerInterval) float64 {
	var cost float64
	for _, window := range windows {
		cost += window.End - window.Start + taterMarkerWindowOverhead
	}
	return cost
}

// taterMarkerFFmpegLines streams lines from FFmpeg with a fixed-size buffer.
// Even an unusually long log line cannot grow the buffer.
type taterMarkerFFmpegLines struct {
	line   [taterMarkerMaxOutputLine]byte
	used   int
	handle func([]byte)
}

func (w *taterMarkerFFmpegLines) Write(p []byte) (int, error) {
	size := len(p)
	for len(p) > 0 {
		line, rest, ended := bytes.Cut(p, []byte{'\n'})
		w.used += copy(w.line[w.used:], line)
		if ended {
			w.flush()
		}
		p = rest
	}
	return size, nil
}

func (w *taterMarkerFFmpegLines) flush() {
	if w.used > 0 {
		w.handle(w.line[:w.used])
		w.used = 0
	}
}

func runTaterMediaMarkerFFmpeg(
	ctx context.Context, ffmpegPath string, mediaPath string, pass taterMediaMarkerPass, decodeArgs []string,
) (taterMediaMarkerIntervals, error) {
	// Abort on the first decode error instead of processing the rest of a damaged track.
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "level+info", "-xerror", "-threads", "2"}
	bounded := pass.End > 0
	if bounded {
		args = append(args, "-progress", "pipe:1")
	}
	useHardware := pass.Video && len(decodeArgs) > 0
	if useHardware {
		args = append(args, decodeArgs...)
	} else if pass.Video {
		args = append(args, "-hwaccel", "none")
	}
	// Input-side seeking skips decoding the earlier parts of the video. FFmpeg
	// rebases filter timestamps to the seek point, so add it back below.
	seekMicros := int64(math.Round(pass.Start * 1e6))
	if seekMicros > 0 {
		args = append(args, "-ss", strconv.FormatInt(seekMicros, 10)+"us")
	}
	args = append(args, "-i", mediaPath)
	if bounded {
		args = append(args, "-t", strconv.FormatFloat(pass.End-pass.Start, 'f', 6, 64))
	}
	if pass.Video {
		args = append(args, "-map", "0:v:0", "-vf", "scale=320:-2,blackdetect=d=0.15:pic_th=0.97:pix_th=0.10")
	}
	if pass.Audio {
		args = append(args, "-map", "0:a:0", "-af", "silencedetect=n=-45dB:d=0.15")
	}
	args = append(args, "-sn", "-dn", "-f", "null", "-")
	passCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var events bytes.Buffer
	var diagnostics limitedBuffer
	var seekUnreliable, eventOverflow, audioDecodeFailed bool
	stderr := &taterMarkerFFmpegLines{handle: func(line []byte) {
		if bytes.Contains(line, []byte("black_start:")) ||
			bytes.Contains(line, []byte("silence_start:")) || bytes.Contains(line, []byte("silence_end:")) {
			if events.Len()+len(line)+1 > taterMarkerMaxEventBytes {
				eventOverflow = true
				cancel()
				return
			}
			events.Write(line)
			events.WriteByte('\n')
			return
		}
		if bounded && !seekUnreliable {
			lower := bytes.ToLower(line)
			seekUnreliable = bytes.Contains(lower, []byte("could not seek")) ||
				bytes.Contains(lower, []byte("seek failed")) || bytes.Contains(lower, []byte("non-monoton"))
		}
		if bytes.Contains(line, []byte("[error]")) || bytes.Contains(line, []byte("[fatal]")) ||
			bytes.Contains(line, []byte("[panic]")) {
			if bytes.Contains(line, []byte("[aist#")) && bytes.Contains(line, []byte("[dec:")) {
				audioDecodeFailed = true
			}
			_, _ = diagnostics.Write(line)
			_, _ = diagnostics.Write([]byte{'\n'})
		}
	}}
	var lastMicros int64
	progress := &taterMarkerFFmpegLines{handle: func(line []byte) {
		if value, ok := bytes.CutPrefix(line, []byte("out_time_us=")); ok {
			lastMicros, _ = strconv.ParseInt(string(bytes.TrimSpace(value)), 10, 64)
		}
	}}

	command := exec.CommandContext(passCtx, ffmpegPath, args...)
	command.Stderr = stderr
	if bounded {
		command.Stdout = progress
	}
	err := command.Run()
	stderr.flush()
	progress.flush()
	if ctx.Err() != nil {
		return taterMediaMarkerIntervals{}, ctx.Err()
	}
	if eventOverflow {
		return taterMediaMarkerIntervals{}, fmt.Errorf("FFmpeg produced too many marker events")
	}
	if err != nil {
		scanErr := fmt.Errorf("FFmpeg marker scan failed: %w", err)
		if detail := strings.TrimSpace(diagnostics.String()); detail != "" {
			scanErr = fmt.Errorf("FFmpeg marker scan failed: %s",
				conciseUpscalingProbeError(errors.New(detail)))
		}
		var exit *exec.ExitError
		if useHardware && !audioDecodeFailed && errors.As(err, &exit) && exit.ExitCode() > 0 {
			scanErr = fmt.Errorf("%w: %w", errTaterMarkerHardwareDecode, scanErr)
		}
		return taterMediaMarkerIntervals{}, scanErr
	}
	if bounded && (seekUnreliable || lastMicros <= 0 ||
		math.Abs(float64(lastMicros)/1e6-(pass.End-pass.Start)) > taterMarkerSeekPadding) {
		return taterMediaMarkerIntervals{}, errTaterMarkerNeedsSequentialScan
	}
	black, silence := parseTaterMarkerIntervals(events.String())
	offset := float64(seekMicros) / 1e6
	for _, intervals := range [][]taterMediaMarkerInterval{black, silence} {
		for i := range intervals {
			intervals[i].Start += offset
			intervals[i].End += offset
		}
	}
	return taterMediaMarkerIntervals{Black: black, Silence: silence}, nil
}
