package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaterMediaMarkerScanDetectsBreaksAndCredits(t *testing.T) {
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
			info, err := os.Stat(path)
			require.NoError(t, err)
			markers, err := scanTaterMediaMarkerFile(t.Context(), cfg, path, info, float64(test.duration))
			require.NoError(t, err)
			require.NotNil(t, markers.Credits)
			assert.InDelta(t, test.creditsStart, markers.Credits.StartSeconds, 0.05)
			require.Len(t, markers.CommercialBreaks, test.expectedBreaks)
			if test.expectedBreaks > 0 {
				assert.InDelta(t, 180.2, markers.CommercialBreaks[0].StartSeconds, 0.05)
				assert.InDelta(t, 600.2, markers.CommercialBreaks[1].StartSeconds, 0.05)
			}
		})
	}
}
