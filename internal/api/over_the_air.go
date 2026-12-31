package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

const (
	OverTheAirLineupPath = "/api/tater/ota/lineup"
	OverTheAirStreamPath = "/api/tater/ota/stream"
)

var overTheAirChannelNumber = regexp.MustCompile("^[0-9]{1,5}([.][0-9]{1,3})?$")

type OverTheAirHandler struct {
	config  config.ConfigGetter
	tracker *StreamTracker
	feeds   overTheAirFeeds
	http    *http.Client
	resolve func(context.Context, netip.Addr) netip.Addr
}

func NewOverTheAirHandler(getConfig config.ConfigGetter, tracker *StreamTracker) *OverTheAirHandler {
	return &OverTheAirHandler{
		config: getConfig, tracker: tracker, resolve: resolveHDHomeRun,
		http: &http.Client{
			Transport: &http.Transport{
				DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
				ResponseHeaderTimeout: 10 * time.Second,
				DisableKeepAlives:     true,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func openHDHomeRun(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, errors.New("HDHomeRun did not supply the requested feed")
	}
	return resp.Body, nil
}

func normalizeOverTheAirChannel(number string) string {
	parts := strings.Split(number, ".")
	for i, part := range parts {
		parts[i] = strings.TrimLeft(part, "0")
		if parts[i] == "" {
			parts[i] = "0"
		}
	}
	return strings.Join(parts, ".")
}

func (h *OverTheAirHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cfg := h.config()
	player, authorized := findTaterPlayerByToken(cfg, taterStreamPlayerToken(r))
	if !authorized {
		http.Error(w, "Pair with Tater Tube Server first", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Use GET to tune a station", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	lineup, channel := r.URL.Path == OverTheAirLineupPath, q.Get("channel")
	if r.URL.Path == "/api/tater/local/stream" {
		channel = q.Get("xbox_tuner")
		lineup = channel == "lineup"
	}
	if !lineup && !overTheAirChannelNumber.MatchString(channel) {
		http.Error(w, "Invalid channel number", http.StatusBadRequest)
		return
	}
	requested, ok := config.ParseHDHomeRunAddress(cfg.OverTheAir.HDHomeRunAddress)
	if !ok {
		http.Error(w, "Check the HDHomeRun address in Over The Air settings", http.StatusServiceUnavailable)
		return
	}
	ip := h.resolve(r.Context(), requested)
	if !ip.IsValid() {
		http.Error(w, "Couldn't find the HDHomeRun. Check Over The Air settings on the server.", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if lineup {
		h.lineup(w, r, ip)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	channel = normalizeOverTheAirChannel(channel)
	station := overTheAirStation{tuner: ip, channel: channel}
	source, err := h.feeds.subscribe(ctx, station, func(ctx context.Context) (io.ReadCloser, error) {
		return openHDHomeRun(ctx, h.http, "http://"+ip.String()+":5004/auto/v"+channel)
	})
	if err != nil {
		http.Error(w, "Couldn't tune this channel on the HDHomeRun", http.StatusBadGateway)
		return
	}
	defer source.release()
	if h.tracker != nil {
		stream := h.tracker.AddStream("Channel "+channel, "Over The Air", taterPlayerDisplayName(player), r.RemoteAddr, r.UserAgent(), 0)
		h.tracker.SetPlayerID(stream.ID, player.ID)
		h.tracker.SetCancelFunc(stream.ID, cancel)
		defer h.tracker.Remove(stream.ID)
		w = &trackedResponseWriter{ResponseWriter: w, stream: stream, streamTracker: h.tracker}
		if q.Get("retro_output") == xboxRetroFormat {
			format := xboxVideoFormat(q.Get("retro_quality"), q.Get("retro_display"), q.Get("retro_codec"))
			h.tracker.SetTranscodingInfo(stream.ID, format, "Retro Xbox", "none", "", xboxVideoCodec(format), false)
		} else if q.Get("retro_output") == "switch-mpegts-v1" {
			h.tracker.SetTranscodingInfo(stream.ID, "hdmi_720p", "Switch Over The Air", "none", "", "h264", false)
		}
	}
	if q.Get("retro_output") == xboxRetroFormat {
		h.serveXbox(w, r.WithContext(ctx), effectiveFFmpegPath(cfg.Transcoding.FFmpegPath), source, cancel)
		return
	}
	if q.Get("retro_output") == "switch-mpegts-v1" {
		h.serveSwitch(w, r.WithContext(ctx), cfg.Transcoding, source, cancel)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	_, _ = io.Copy(w, source)
}

type overTheAirChannel struct {
	Number    string `json:"number"`
	Title     string `json:"title"`
	StreamURL string `json:"streamUrl"`
}

func (h *OverTheAirHandler) lineup(w http.ResponseWriter, r *http.Request, ip netip.Addr) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	body, err := openHDHomeRun(ctx, h.http, "http://"+ip.String()+"/lineup.json")
	if err != nil {
		http.Error(w, "Couldn't read channels from the HDHomeRun", http.StatusBadGateway)
		return
	}
	defer body.Close()
	var rows []struct {
		GuideNumber, GuideName string
		Tags                   json.RawMessage
		DRM                    int
	}
	if json.NewDecoder(io.LimitReader(body, 2<<20)).Decode(&rows) != nil {
		http.Error(w, "Invalid HDHomeRun lineup", http.StatusBadGateway)
		return
	}
	channels := make([]overTheAirChannel, 0, len(rows))
	for _, row := range rows {
		if row.DRM == 0 && !strings.Contains(strings.ToLower(string(row.Tags)), "drm") && overTheAirChannelNumber.MatchString(row.GuideNumber) {
			channels = append(channels, overTheAirChannel{
				Number: row.GuideNumber, Title: row.GuideName,
				StreamURL: OverTheAirStreamPath + "?channel=" + row.GuideNumber,
			})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"channels": channels}})
}

func (h *OverTheAirHandler) serveXbox(w http.ResponseWriter, r *http.Request, ffmpeg string, source io.Reader, cancel context.CancelFunc) {
	q := r.URL.Query()
	format := xboxVideoFormat(q.Get("retro_quality"), q.Get("retro_display"), q.Get("retro_codec"))
	args := xboxArgs("pipe:0", 0, 0, format)
	for i, arg := range args {
		if arg == "mov" {
			args[i] = "mpegts"
			break
		}
	}
	cmd := exec.CommandContext(r.Context(), ffmpeg, args...)
	cmd.Stdin = source
	cmd.WaitDelay = 2 * time.Second
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "FFmpeg unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "video/x-msvideo")
	w.Header().Set("X-Tater-Output", format)
	written, streamErr := io.Copy(w, out)
	clientGone := r.Context().Err() != nil
	if streamErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	cancel()
	if !clientGone {
		slog.Warn("Over The Air console stream ended", "channel", q.Get("channel"),
			"bytes", written, "stream_error", streamErr, "ffmpeg_error", waitErr,
			"ffmpeg_stderr", stderr.String())
	}
}

func (h *OverTheAirHandler) serveSwitch(w http.ResponseWriter, r *http.Request, cfg config.TranscodingConfig, source io.Reader, cancel context.CancelFunc) {
	args := buildFFmpegTranscodeArgsWithOptions(cfg, transcodeProfiles["hdmi_720p"],
		"none", transcodeCodecH264, transcodeOutputOptions{})
	cmd := exec.CommandContext(r.Context(), effectiveFFmpegPath(cfg.FFmpegPath), args...)
	cmd.Stdin = source
	cmd.WaitDelay = 2 * time.Second
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "FFmpeg unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("X-Tater-Output", "switch-mpegts-v1")
	w.Header().Set("X-Tater-Transcode-Profile", "hdmi_720p")
	written, streamErr := io.Copy(w, out)
	clientGone := r.Context().Err() != nil
	if streamErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	cancel()
	if !clientGone {
		slog.Warn("Over The Air Switch stream ended", "channel", r.URL.Query().Get("channel"),
			"bytes", written, "stream_error", streamErr, "ffmpeg_error", waitErr,
			"ffmpeg_stderr", stderr.String())
	}
}
