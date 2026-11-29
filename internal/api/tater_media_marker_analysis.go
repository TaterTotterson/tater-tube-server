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
)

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
	decoder := taterMediaMarkerHardwareDecodeArgs(cfg)
	run := func(pass taterMediaMarkerPass) (taterMediaMarkerIntervals, error) {
		if !pass.Video || len(decoder) == 0 {
			return runTaterMediaMarkerFFmpeg(ctx, ffmpeg, path, pass, nil)
		}
		intervals, err := runTaterMediaMarkerFFmpeg(ctx, ffmpeg, path, pass, decoder)
		if err == nil || ctx.Err() != nil {
			return intervals, err
		}
		// Retry with software and keep that decoder for the rest of this file.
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
		breaks, credits, ok := scanTaterMediaMarkerWindows(run, duration, hasAudio, chapter, findBreaks)
		if ok {
			return breaks, credits, nil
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

func scanTaterMediaMarkerWindows(
	run func(taterMediaMarkerPass) (taterMediaMarkerIntervals, error),
	duration float64, hasAudio bool, credits *taterMediaMarker, findBreaks bool,
) ([]taterMediaMarker, *taterMediaMarker, bool) {
	tailStart := max(0, duration-taterMediaMarkerCreditsWindow(duration)-taterMarkerSeekPadding)
	var silence []taterMediaMarkerInterval
	var windows []taterMediaMarkerInterval
	if findBreaks {
		intervals, err := run(taterMediaMarkerPass{Audio: true, End: duration})
		if err != nil {
			return nil, nil, false
		}
		silence = intervals.Silence
		windows = taterMediaMarkerBreakWindows(silence, duration, credits)
		budget := duration * taterMarkerMaxWindowFraction
		if credits == nil {
			budget -= duration - tailStart
		}
		if len(windows) > taterMarkerMaxBreakWindows || taterMediaMarkerWindowCost(windows) > budget {
			return nil, nil, false
		}
	}

	if credits == nil {
		// Short clips already inside the credits window gain nothing from seeking.
		if tailStart == 0 {
			return nil, nil, false
		}
		tail, err := run(taterMediaMarkerPass{Video: true, Audio: hasAudio && !findBreaks, Start: tailStart, End: duration})
		if err != nil {
			return nil, nil, false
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
			return nil, nil, false
		}
		black = append(black, intervals.Black...)
	}
	return detectTaterCommercialBreaks(black, silence, duration, credits), credits, true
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

func runTaterMediaMarkerFFmpeg(
	ctx context.Context, ffmpegPath string, mediaPath string, pass taterMediaMarkerPass, decodeArgs []string,
) (taterMediaMarkerIntervals, error) {
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info", "-threads", "2"}
	bounded := pass.End > 0
	if bounded {
		args = append(args, "-xerror", "-abort_on", "empty_output_stream", "-progress", "pipe:1")
	}
	args = append(args, decodeArgs...)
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
	var progress, output bytes.Buffer
	command := exec.CommandContext(ctx, ffmpegPath, args...)
	command.Stdout = &progress
	command.Stderr = &output
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(output.String())
		if detail == "" {
			detail = err.Error()
		}
		return taterMediaMarkerIntervals{}, fmt.Errorf(
			"FFmpeg marker scan failed: %s", conciseUpscalingProbeError(errors.New(detail)),
		)
	}
	if bounded && !taterMediaMarkerPassComplete(progress.String(), output.String(), pass) {
		return taterMediaMarkerIntervals{}, fmt.Errorf("FFmpeg did not cover the requested marker scan interval")
	}
	black, silence := parseTaterMarkerIntervals(output.String())
	offset := float64(seekMicros) / 1e6
	for _, intervals := range [][]taterMediaMarkerInterval{black, silence} {
		for i := range intervals {
			intervals[i].Start += offset
			intervals[i].End += offset
		}
	}
	return taterMediaMarkerIntervals{Black: black, Silence: silence}, nil
}

func taterMediaMarkerPassComplete(progress, output string, pass taterMediaMarkerPass) bool {
	diagnostic := strings.ToLower(output)
	if strings.Contains(diagnostic, "could not seek") || strings.Contains(diagnostic, "seek failed") ||
		strings.Contains(diagnostic, "non-monoton") {
		return false
	}
	const prefix = "out_time_us="
	position := strings.LastIndex(progress, prefix)
	if position < 0 {
		return false
	}
	value, _, _ := strings.Cut(progress[position+len(prefix):], "\n")
	micros, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || micros <= 0 {
		return false
	}
	return math.Abs(float64(micros)/1e6-(pass.End-pass.Start)) <= taterMarkerSeekPadding
}
