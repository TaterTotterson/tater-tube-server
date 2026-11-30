package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaterMediaMarkerWindowsMatchSequentialScan(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || effectiveFFprobePath(ffmpeg) == "" {
		t.Skip("FFmpeg and FFprobe are needed for the marker timing test")
	}
	for _, test := range []struct {
		name           string
		duration       int
		creditsStart   int
		expectedBreaks int
		extension      string
		audioCodec     string
	}{
		{name: "short episode", duration: 900, creditsStart: 810, extension: ".mp4", audioCodec: "aac"},
		{name: "feature", duration: 1230, creditsStart: 1150, expectedBreaks: 2, extension: ".mkv", audioCodec: "pcm_s16le"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "test"+test.extension)
			durationArg := strconv.Itoa(test.duration)
			creditsArg := strconv.Itoa(test.creditsStart)
			video := "color=c=white:s=64x36:r=25:d=" + durationArg +
				`,drawbox=c=black:t=fill:enable='between(t,180.12,180.32)+between(t,600,600.36)+between(t,696,705)+between(t,` + creditsArg + `,` + durationArg + `)'`
			audio := "sine=frequency=500:sample_rate=8000:duration=" + durationArg +
				`,volume=0:enable='between(t,180.10,180.40)+between(t,450,450.40)+between(t,600,600.45)+between(t,700,700.45)'`
			output, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error",
				"-f", "lavfi", "-i", video, "-f", "lavfi", "-i", audio,
				"-c:v", "mpeg4", "-g", "125", "-c:a", test.audioCodec, path).CombinedOutput()
			require.NoError(t, err, "%s", output)
			cfg := config.DefaultConfig(root)
			cfg.Transcoding.FFmpegPath = ffmpeg
			cfg.Transcoding.HardwareAcceleration = "none"
			probe, err := taterMediaMarkerProbeFile(t.Context(), cfg, path)
			require.NoError(t, err)
			duration, err := strconv.ParseFloat(probe.Format.Duration, 64)
			require.NoError(t, err)

			full, err := runTaterMediaMarkerFFmpeg(t.Context(), ffmpeg, path, taterMediaMarkerPass{Video: true, Audio: true}, nil)
			require.NoError(t, err)
			wantCredits := detectTaterCredits(nil, full.Black, full.Silence, duration)
			require.NotNil(t, wantCredits)
			assert.InDelta(t, test.creditsStart, wantCredits.StartSeconds, 0.05)
			wantBreaks := detectTaterCommercialBreaks(full.Black, full.Silence, duration, wantCredits)
			require.Len(t, wantBreaks, test.expectedBreaks)

			var decodedVideo float64
			run := func(pass taterMediaMarkerPass) (taterMediaMarkerIntervals, error) {
				if pass.Video {
					decodedVideo += pass.End - pass.Start
				}
				return runTaterMediaMarkerFFmpeg(t.Context(), ffmpeg, path, pass, nil)
			}
			gotBreaks, gotCredits, err := scanTaterMediaMarkerWindows(run, duration, true, nil, test.expectedBreaks > 0)
			require.NoError(t, err, "the bounded scan should complete without falling back")
			assert.Less(t, decodedVideo, duration/4)
			require.NotNil(t, gotCredits)
			assert.InDelta(t, wantCredits.StartSeconds, gotCredits.StartSeconds, 0.01)
			require.Len(t, gotBreaks, len(wantBreaks))
			for i := range wantBreaks {
				assert.InDelta(t, wantBreaks[i].StartSeconds, gotBreaks[i].StartSeconds, 0.01)
			}
		})
	}
}

func TestTaterMediaMarkerScanFallsBackWhenSeekReturnsPartialVideo(t *testing.T) {
	root := t.TempDir()
	ffmpeg := filepath.Join(root, "ffmpeg")
	script := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "-ss" ]; then
    printf 'out_time_us=3000000\nprogress=end\n'
    exit 0
  fi
done
printf 'black_start:810 black_end:900 black_duration:90\n' >&2
`
	require.NoError(t, os.WriteFile(ffmpeg, []byte(script), 0755))
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.Transcoding.HardwareAcceleration = "none"
	var probe taterMediaMarkerProbe
	require.NoError(t, json.Unmarshal([]byte(`{"streams":[{"codec_type":"video"}],"format":{"start_time":"0","format_name":"matroska,webm","duration":"900"}}`), &probe))
	breaks, credits, err := analyzeTaterMediaMarkers(t.Context(), cfg, filepath.Join(root, "test.mkv"), probe, 900)
	require.NoError(t, err)
	assert.Empty(t, breaks)
	require.NotNil(t, credits)
	assert.Equal(t, 810.0, credits.StartSeconds)
}

func TestTaterMediaMarkerChapterCanSkipVideoDecode(t *testing.T) {
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = filepath.Join(root, "unavailable-ffmpeg")
	var probe taterMediaMarkerProbe
	require.NoError(t, json.Unmarshal([]byte(`{
		"streams":[{"codec_type":"video"}],
		"chapters":[{"start_time":"810","end_time":"900","tags":{"title":"End Credits"}}]
	}`), &probe))
	breaks, credits, err := analyzeTaterMediaMarkers(t.Context(), cfg, filepath.Join(root, "test.mkv"), probe, 900)
	require.NoError(t, err)
	assert.Empty(t, breaks)
	require.NotNil(t, credits)
	assert.Equal(t, 810.0, credits.StartSeconds)
}

func TestTaterMediaMarkerScanSkipsDecodeFailureAndContinues(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"BrokenTargeted.mkv", "BrokenSequential.mkv", "Good.mkv"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("video"), 0644))
	}
	ffmpeg := filepath.Join(root, "ffmpeg")
	ffmpegScript := `#!/bin/sh
printf '%s\n' "$*" >> "${0}.args"
case " $* " in
  *" -xerror "*) ;;
  *) exit 2 ;;
esac
case "$*" in
  *Broken*.mkv*)
    awk 'BEGIN {for (i=0;i<16384;i++) print "[info] noisy diagnostic before decode failure"}' >&2
    printf '[truehd] [error] No restart header present in substream 0.\n' >&2
    printf '[aist#0:1/truehd] [dec:truehd] [error] Error submitting packet to decoder\n' >&2
    exit 69
    ;;
esac
awk 'BEGIN {for (i=0;i<16384;i++) print "[info] noisy diagnostic before marker"}' >&2
printf 'black_start:1700 black_end:1798 black_duration:98\n' >&2
`
	ffprobeScript := `#!/bin/sh
case "$*" in
  *BrokenTargeted.mkv*) format='matroska,webm' ;;
  *) format='mpegts' ;;
esac
printf '{"streams":[{"codec_type":"video"},{"codec_type":"audio"}],"format":{"duration":"1800","start_time":"0","format_name":"%s"}}\n' "$format"
`
	require.NoError(t, os.WriteFile(ffmpeg, []byte(ffmpegScript), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ffprobe"), []byte(ffprobeScript), 0755))
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.Transcoding.HardwareAcceleration = "qsv"
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID: "movies", LibraryType: "movies", Paths: []string{root}, Enabled: boolPtr(true),
	}}
	index := taterLocalLibraryIndex{Files: []taterLocalLibraryFileIndex{
		{CategoryID: "movies", LibraryType: "movies", Path: "BrokenTargeted.mkv"},
		{CategoryID: "movies", LibraryType: "movies", Path: "BrokenSequential.mkv"},
		{CategoryID: "movies", LibraryType: "movies", Path: "Good.mkv"},
	}}
	summary, err := scanTaterMediaMarkers(t.Context(), cfg, &index, nil)
	require.NoError(t, err)
	require.Equal(t, 3, summary.Processed)
	require.Equal(t, 2, summary.Failed)
	require.Equal(t, 1, summary.Sidecars)
	require.Len(t, summary.Errors, 2)
	for _, diagnostic := range summary.Errors {
		assert.Contains(t, diagnostic, "No restart header present")
		assert.NotContains(t, diagnostic, "noisy diagnostic")
	}
	assert.NoFileExists(t, filepath.Join(root, "BrokenTargeted.tater-markers.json"))
	assert.NoFileExists(t, filepath.Join(root, "BrokenSequential.tater-markers.json"))
	sidecar, err := readTaterMediaMarkerSidecar(filepath.Join(root, "Good.tater-markers.json"))
	require.NoError(t, err)
	require.NotNil(t, sidecar.Credits)
	assert.Equal(t, 1700.0, sidecar.Credits.StartSeconds)
	args, err := os.ReadFile(ffmpeg + ".args")
	require.NoError(t, err)
	calls := strings.Split(strings.TrimSpace(string(args)), "\n")
	require.Len(t, calls, 3, "an audio decoder error must not cause a retry")
	assert.Contains(t, calls[0], "BrokenTargeted.mkv")
	assert.NotContains(t, calls[0], "-hwaccel", "the targeted audio pass should skip GPU decoding")
	assert.Contains(t, calls[1], "BrokenSequential.mkv")
	assert.Contains(t, calls[1], "-hwaccel qsv")
}
