package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/require"
)

const overTheAirTestToken = "test-ota-player"

func TestOverTheAirViewerSurvivesTranscoderReadPause(t *testing.T) {
	// A console can pause reading tuner packets while FFmpeg drains a video
	// frame. A short burst must remain available when it resumes.
	payload := bytes.Repeat([]byte{0x47}, 188*64*192)
	station := overTheAirStation{tuner: netip.MustParseAddr("192.168.1.40"), channel: "3.1"}
	var feeds overTheAirFeeds
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	viewer, err := feeds.subscribe(t.Context(), station, func(context.Context) (io.ReadCloser, error) {
		return reader, nil
	})
	require.NoError(t, err)
	defer viewer.release()
	finished := make(chan error, 1)
	go func() {
		_, err := writer.Write(payload)
		_ = writer.CloseWithError(err)
		finished <- err
	}()
	// Let the tuner producer finish before the transcoder starts reading.
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("tuner producer did not finish")
	}
	got, err := io.ReadAll(viewer)
	require.NoError(t, err)
	require.Equal(t, payload, got)
}

func TestOverTheAirConsoleStreamProducesAVI(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	fixture := filepath.Join(t.TempDir(), "channel.ts")
	command := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "1", "-c:v", "mpeg2video", "-c:a", "mp2", "-f", "mpegts", fixture)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("create tuner fixture: %v: %s", err, output)
	}
	tuner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auto/v3.1" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, fixture)
	}))
	defer tuner.Close()
	cfg := config.DefaultConfig(t.TempDir())
	cfg.OverTheAir.HDHomeRunAddress = "192.168.1.40"
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", TokenHash: hashTaterSecret(overTheAirTestToken)}}
	handler := NewOverTheAirHandler(func() *config.Config { return cfg }, nil)
	handler.resolve = func(_ context.Context, ip netip.Addr) netip.Addr { return ip }
	handler.http.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, tuner.Listener.Addr().String())
	}}
	req := httptest.NewRequest(http.MethodGet,
		OverTheAirStreamPath+"?channel=3.1&retro_output=xbox-avi-v1&retro_quality=dvd&retro_display=wide", nil)
	req.Header.Set("Authorization", "Bearer "+overTheAirTestToken)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, xboxXvidWide, response.Header().Get("X-Tater-Output"))
	require.True(t, bytes.HasPrefix(response.Body.Bytes(), []byte("RIFF")))
	require.Contains(t, response.Body.String(), "movi")
	require.Contains(t, response.Body.String(), "00dc")

	switchRequest := httptest.NewRequest(http.MethodGet,
		OverTheAirStreamPath+"?channel=3.1&retro_output=switch-mpegts-v1", nil)
	switchRequest.Header.Set("Authorization", "Bearer "+overTheAirTestToken)
	switchResponse := httptest.NewRecorder()
	handler.ServeHTTP(switchResponse, switchRequest)
	require.Equal(t, http.StatusOK, switchResponse.Code)
	require.Equal(t, "switch-mpegts-v1", switchResponse.Header().Get("X-Tater-Output"))
	require.Equal(t, "video/mp2t", switchResponse.Header().Get("Content-Type"))
	require.Greater(t, switchResponse.Body.Len(), 188)
	require.Equal(t, byte(0x47), switchResponse.Body.Bytes()[0])
	switchFile := filepath.Join(t.TempDir(), "switch-channel.ts")
	require.NoError(t, os.WriteFile(switchFile, switchResponse.Body.Bytes(), 0600))
	ffprobe, probeErr := exec.LookPath("ffprobe")
	if probeErr == nil {
		probe := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=codec_name",
			"-of", "default=noprint_wrappers=1", switchFile)
		streams, err := probe.CombinedOutput()
		require.NoError(t, err, string(streams))
		require.Contains(t, string(streams), "codec_name=h264")
		require.Contains(t, string(streams), "codec_name=aac")
	}
}

func TestOverTheAirViewersShareOneTunerPerStation(t *testing.T) {
	var starts, active atomic.Int32
	first := bytes.Repeat([]byte{3}, 188*64)
	second := bytes.Repeat([]byte{8}, 188*64)
	tuner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := first
		switch r.URL.Path {
		case "/auto/v3.1":
		case "/auto/v8.1":
			data = second
		default:
			http.NotFound(w, r)
			return
		}
		starts.Add(1)
		active.Add(1)
		defer active.Add(-1)
		tick := time.NewTicker(8 * time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := w.Write(data); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
			}
		}
	}))
	defer tuner.Close()

	cfg := config.DefaultConfig(t.TempDir())
	cfg.OverTheAir.HDHomeRunAddress = "192.168.1.40"
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", TokenHash: hashTaterSecret(overTheAirTestToken)}}
	handler := NewOverTheAirHandler(func() *config.Config { return cfg }, nil)
	handler.resolve = func(_ context.Context, ip netip.Addr) netip.Addr { return ip }
	handler.http.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, tuner.Listener.Addr().String())
	}}
	server := httptest.NewServer(handler)
	defer server.Close()
	client := &http.Client{Timeout: 4 * time.Second}
	open := func(path string, data []byte) io.ReadCloser {
		req, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+overTheAirTestToken)
		resp, err := client.Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = resp.Body.Close() })
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.Equal(t, "video/mp2t", resp.Header.Get("Content-Type"))
		buf := make([]byte, len(data))
		_, err = io.ReadFull(resp.Body, buf)
		require.NoError(t, err)
		require.True(t, bytes.Equal(buf, data))
		return resp.Body
	}
	a := open(OverTheAirStreamPath+"?channel=3.1", first)
	defer a.Close()
	// Older Xbox clients and differently padded station numbers use the same feed.
	b := open("/api/tater/local/stream?xbox_tuner=03.01&xbox_tuner_host=192.168.1.80", first)
	defer b.Close()
	require.EqualValues(t, 1, starts.Load())
	require.EqualValues(t, 1, active.Load())
	c := open(OverTheAirStreamPath+"?channel=8.1", second)
	defer c.Close()
	require.EqualValues(t, 2, starts.Load())

	require.NoError(t, a.Close())
	buf := make([]byte, len(first))
	_, err := io.ReadFull(b, buf)
	require.NoError(t, err)
	require.True(t, bytes.Equal(buf, first))
	require.EqualValues(t, 2, active.Load())
	require.NoError(t, b.Close())
	require.Eventually(t, func() bool { return active.Load() == 1 }, time.Second, 10*time.Millisecond)
	require.NoError(t, c.Close())
	require.Eventually(t, func() bool { return active.Load() == 0 }, time.Second, 10*time.Millisecond)
}

func TestOverTheAirLineupUsesServerSettings(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.OverTheAir.HDHomeRunAddress = "192.168.1.40"
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", TokenHash: hashTaterSecret(overTheAirTestToken)}}
	handler := NewOverTheAirHandler(func() *config.Config { return cfg }, nil)
	handler.resolve = func(_ context.Context, ip netip.Addr) netip.Addr { return ip }
	tuner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "192.168.1.40" || r.URL.Path != "/lineup.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `[{"GuideNumber":"3.1","GuideName":"Local Station","Tags":["hd"]},
			{"GuideNumber":"4.1","GuideName":"Protected","DRM":1},
			{"GuideNumber":"5.1","GuideName":"Also Protected","Tags":"drm"}]`)
	}))
	defer tuner.Close()
	handler.http.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, tuner.Listener.Addr().String())
	}}

	req := httptest.NewRequest(http.MethodGet, OverTheAirLineupPath+"?xbox_tuner_host=192.168.1.90", nil)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, req)
	require.Equal(t, http.StatusUnauthorized, result.Code)
	req.Header.Set("Authorization", "Bearer "+overTheAirTestToken)
	result = httptest.NewRecorder()
	handler.ServeHTTP(result, req)
	require.Equal(t, http.StatusOK, result.Code)
	var lineup struct {
		Data struct{ Channels []overTheAirChannel }
	}
	require.NoError(t, json.Unmarshal(result.Body.Bytes(), &lineup))
	require.Equal(t, []overTheAirChannel{{Number: "3.1", Title: "Local Station", StreamURL: OverTheAirStreamPath + "?channel=3.1"}}, lineup.Data.Channels)

	query := url.Values{"channel": {"../path"}}
	req = httptest.NewRequest(http.MethodGet, OverTheAirStreamPath+"?"+query.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+overTheAirTestToken)
	result = httptest.NewRecorder()
	handler.ServeHTTP(result, req)
	require.Equal(t, http.StatusBadRequest, result.Code)
}

func TestHDHomeRunDiscoveryVerifiesDevice(t *testing.T) {
	packet := []byte{0, 3, 0, 12, 1, 4, 0, 0, 0, 1, 2, 4, 0x10, 0x23, 0x45, 0x67}
	packet = binary.LittleEndian.AppendUint32(packet, crc32.ChecksumIEEE(packet))
	require.True(t, hdHomeRunDiscoveryReply(packet))
	require.False(t, hdHomeRunDiscoveryReply(packet[:len(packet)-1]))
	packet[9] = 2
	require.False(t, hdHomeRunDiscoveryReply(packet))
	binary.LittleEndian.PutUint32(packet[16:], crc32.ChecksumIEEE(packet[:16]))
	require.False(t, hdHomeRunDiscoveryReply(packet))
}
