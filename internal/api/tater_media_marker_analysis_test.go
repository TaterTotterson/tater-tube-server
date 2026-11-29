package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
			gotBreaks, gotCredits, ok := scanTaterMediaMarkerWindows(run, duration, true, nil, test.expectedBreaks > 0)
			require.True(t, ok, "the bounded scan should complete without falling back")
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
