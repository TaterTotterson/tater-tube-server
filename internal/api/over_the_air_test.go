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
	"sync/atomic"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/require"
)

const overTheAirTestToken = "test-ota-player"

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
