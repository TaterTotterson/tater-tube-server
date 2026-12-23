package api

import (
	"context"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"time"
)

// A separate opt-in format for the native nxdk player. The xbox_480p
// H.264 preset remains available to XBMC. AVI is streamed without seeking.
const xboxRetroFormat = "xbox-avi-v1"
const xboxAudioFormat = "xbox-pcm-v1"

func xboxArgs(input string, start, duration float64, music bool) []string {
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
		args = append(args, "-map", "0:v:0", "-map", "0:a:0?", "-vf",
			"fps=24,scale=320:240:force_original_aspect_ratio=decrease,pad=320:240:(ow-iw)/2:(oh-ih)/2,setsar=1,format=rgb555le",
			"-c:v", "rawvideo", "-threads:v", "1")
	}
	args = append(args, "-sn", "-dn", "-map_metadata", "-1", "-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", "-f")
	if music {
		args = append(args, "s16le")
	} else {
		args = append(args, "avi")
	}
	return append(args, "pipe:1")
}

func xboxLocal(w http.ResponseWriter, r *http.Request, ffmpeg, path string) {
	music := r.URL.Query().Get("retro_output") == xboxAudioFormat
	start, _ := strconv.ParseUint(r.URL.Query().Get("retro_start"), 10, 32)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, xboxArgs(path, float64(start), 0, music)...)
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
	w.Header().Set("X-Tater-Output", xboxRetroFormat)
	if music {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Tater-Output", xboxAudioFormat)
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
func xboxPublic(ctx context.Context, ffmpeg string, source *publicReader) (*xboxPublicStream, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, xboxArgs("pipe:0", 0, 0, false)...)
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
