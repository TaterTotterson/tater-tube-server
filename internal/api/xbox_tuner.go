package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"time"
)

var xboxChannelNumber = regexp.MustCompile("^[0-9]{1,5}([.][0-9]{1,3})?$")

// Only the server operator chooses the tuner host. Clients can submit a
// channel number, never a host, file path or stream URL.
func xboxTuner(w http.ResponseWriter, r *http.Request, ffmpeg string) {
	ip, err := netip.ParseAddr(os.Getenv("TATER_XBOX_HDHR"))
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		http.Error(w, "Set TATER_XBOX_HDHR to the tuner's LAN IPv4 address", http.StatusServiceUnavailable)
		return
	}
	channel := r.URL.Query().Get("xbox_tuner")
	lineup := channel == "lineup"
	if !lineup && !xboxChannelNumber.MatchString(channel) {
		http.Error(w, "Invalid channel", 400)
		return
	}
	addr := "http://" + ip.String() + ":5004/auto/v" + channel
	if lineup {
		addr = "http://" + ip.String() + "/lineup.json"
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	client := http.Client{
		Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			ResponseHeaderTimeout: 10 * time.Second, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if lineup {
		client.Timeout = 10 * time.Second
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", addr, nil)
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Tuner unavailable", 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		http.Error(w, "Tuner unavailable", 502)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if lineup {
		var rows []struct {
			GuideNumber, GuideName string
			DRM                    int
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rows) != nil {
			http.Error(w, "Invalid tuner lineup", 502)
			return
		}
		channels := make([]map[string]string, 0, len(rows))
		for _, row := range rows {
			if row.DRM == 0 && xboxChannelNumber.MatchString(row.GuideNumber) {
				channels = append(channels, map[string]string{"number": row.GuideNumber, "title": row.GuideName})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"channels": channels}})
		return
	}
	format := xboxVideoFormat(r.URL.Query().Get("retro_quality"), r.URL.Query().Get("retro_display"), r.URL.Query().Get("retro_codec"))
	args := xboxArgs("pipe:0", 0, 0, format)
	for i, v := range args {
		if v == "mov" {
			args[i] = "mpegts"
			break
		}
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Stdin = resp.Body
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		http.Error(w, "FFmpeg unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "video/x-msvideo")
	w.Header().Set("X-Tater-Output", format)
	_, _ = io.Copy(w, out)
	cancel()
	_ = resp.Body.Close()
	_ = cmd.Wait()
}
