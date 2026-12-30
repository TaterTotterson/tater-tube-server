package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestPublicSwitchTranscodeProducesAV(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe is not installed")
	}
	input := filepath.Join(t.TempDir(), "fixture.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x180:r=24",
		"-f", "lavfi", "-i", "anullsrc=channel_layout=stereo:sample_rate=48000",
		"-t", "2", "-c:v", "mpeg4", "-c:a", "aac", "-movflags", "+faststart", input)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	fixture, err := os.ReadFile(input)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	source := &publicReader{ReadCloser: io.NopCloser(bytes.NewReader(fixture)), cancel: func() {}}
	args := buildFFmpegTranscodeArgsWithOptions(config.TranscodingConfig{},
		transcodeProfiles["hdmi_720p"], "none", transcodeCodecH264, transcodeOutputOptions{})
	stream, err := publicFFmpeg(ctx, ffmpeg, source, args)
	require.NoError(t, err)
	video, readErr := io.ReadAll(io.LimitReader(stream, 4<<20))
	closeErr := stream.Close()
	require.NoError(t, readErr)
	require.NoError(t, closeErr)
	require.Greater(t, len(video), 188)
	require.Equal(t, byte(0x47), video[0])
	probe := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", "-")
	probe.Stdin = bytes.NewReader(video)
	codecs, err := probe.CombinedOutput()
	require.NoError(t, err, string(codecs))
	require.Contains(t, string(codecs), "h264")
	require.Contains(t, string(codecs), "aac")
}

type publicRoundTrip func(*http.Request) (*http.Response, error)

func (f publicRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicAccess(t *testing.T) {
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	cfg.Players.Paired = []config.PlayerConfig{{ID: "retro", TokenHash: hashTaterSecret("one"), LastSeenAt: time.Now().UTC().Format(time.RFC3339)}}
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	s.setupPublicAccessPlayers(app.Group("/api"))
	app.Get("/manage", s.handlePublicAccess)
	app.Post("/manage", s.handlePublicAccess)
	call := func(path, body, token string, status int) []byte {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if strings.Contains(path, "/stream") {
			req.Header.Set("Range", "bytes=2-6")
		}
		resp, err := app.Test(req, 5000)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, status, resp.StatusCode, string(raw))
		return raw
	}
	const base = "/api/v1/player/public-access"
	const list = base + "/PLfixture123456"
	const video = list + "/abcdefghijk"
	call(base, "", "", 401)
	call(list+"/items", "", "invalid", 401)
	call(video+"/stream", "", "invalid", 401)
	call("/manage", `{"playlists":[{"id":"https://bad.example/playlist?list=PLfixture123456","title":"Bad"}]}`, "", 400)
	call("/manage", `{"playlists":[{"id":"PLfixture123456","title":"One"},{"id":"https://www.youtube.com/watch?v=123&list=PLfixture123456","title":"Two"}]}`, "", 400)
	add := `{"playlists":[{"id":"https://www.youtube.com/playlist?list=PLfixture123456&si=discard","title":" Cartoons "}]}`
	call("/manage", add, "", 200)
	call("/manage", add, "", 409)
	var result testAPIResponse[publicAccessLibrary]
	require.NoError(t, json.Unmarshal(call(base, "", "one", 200), &result))
	require.Equal(t, []publicPlaylist{{"PLfixture123456", "Cartoons"}}, result.Data.Playlists)
	resumed := Server{configManager: s.configManager}
	persisted, err := resumed.publicLibrary()
	require.NoError(t, err)
	require.Equal(t, result.Data, persisted)
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("LOOKUPS", dir+"/calls")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "yt-dlp"), []byte(`#!/bin/sh
echo "$*" >>"$LOOKUPS"
case "$*" in
  *--flat-playlist*) echo '{"entries":[{"id":"abcdefghijk","title":"Pilot","duration":60},{"id":"deleted1234","title":"[Deleted video]"}]}' ;;
  *watch?v=abcdefghijk*) echo '{"url":"https://test.googlevideo.com/videoplayback?secret=hidden","http_headers":{"User-Agent":"fixture"}}' ;;
  *) exit 1;;
esac
`), 0755))
	s.publicVideo.transport = publicRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "test.googlevideo.com", r.URL.Host)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Equal(t, "fixture", r.UserAgent())
		if r.Header.Get("Range") == "" {
			return &http.Response{StatusCode: 200, ContentLength: 10,
				Header: http.Header{"Content-Length": {"10"}, "Content-Type": {"video/mp4"}},
				Body:   io.NopCloser(strings.NewReader("0123456789"))}, nil
		}
		require.Equal(t, "bytes=2-6", r.Header.Get("Range"))
		return &http.Response{StatusCode: 206, ContentLength: 5, Header: http.Header{"Content-Range": {"bytes 2-6/10"}, "Content-Length": {"5"}, "Content-Type": {"video/mp4"}}, Body: io.NopCloser(strings.NewReader("23456"))}, nil
	})
	call(base+"/PLother123456/items", "", "one", 404)
	items := string(call(list+"/items", "", "one", 200))
	require.Contains(t, items, "Pilot")
	require.NotContains(t, items, "deleted1234")
	call(list+"/qwertyuiopa/resolve", "", "one", 503)
	resolve := call(video+"/resolve?quality=480", "", "one", 200)
	require.NotContains(t, string(resolve), "googlevideo.com")
	require.Equal(t, "23456", string(call(video+"/stream?quality=480", "", "one", 206)))
	ffmpeg := filepath.Join(dir, "ffmpeg")
	require.NoError(t, os.WriteFile(ffmpeg, []byte("#!/bin/sh\ncase \" $* \" in *\" -f mpegts \"*) printf 'TS-FIXTURE';; *) exit 2;; esac\n"), 0755))
	cfg.Transcoding.FFmpegPath = ffmpeg
	req := httptest.NewRequest(http.MethodGet, video+"/stream?quality=480&retro_output=switch-mpegts-v1", nil)
	req.Header.Set("Authorization", "Bearer one")
	resp, err := app.Test(req, 5000)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode, string(body))
	require.Equal(t, "video/mp2t", resp.Header.Get("Content-Type"))
	require.Equal(t, "hdmi_720p", resp.Header.Get("X-Tater-Transcode-Profile"))
	require.Equal(t, "TS-FIXTURE", string(body))
	call(video+"/stream?quality=480&retro_output=switch-mpegts-v1", "", "one", 400)
	log, err := os.ReadFile(dir + "/calls")
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(string(log), "\n"))
	require.Contains(t, string(log), "height<=480")
	if binary := os.Getenv("TATER_PUBLIC_TEST_CLIENT"); binary != "" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		go func() { _ = app.Listener(ln) }()
		defer app.Shutdown()
		cmd := exec.Command(binary, "serverPlaylists")
		cmd.Env = append(os.Environ(), "TATER_PUBLIC_FIXTURE=http://"+ln.Addr().String())
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		t.Log(string(out))
	}
	call("/manage", `{"revision":1,"playlists":[]}`, "", 200)
	call(video+"/stream", "", "one", 503)
	require.Contains(t, string(call(base, "", "one", 200)), `"playlists":[]`)
}

func TestPublicVideoHosts(t *testing.T) {
	for _, addr := range []string{"https://googlevideo.com.evil.test/", "https://127.0.0.1/", "https://evil@a.googlevideo.com/", "http://a.googlevideo.com/", "https://a.googlevideo.com:8000/"} {
		u, err := url.Parse(addr)
		require.NoError(t, err)
		require.False(t, allowedPublicVideo(u))
	}
}

// Optional network probe. Use a playlist shared by its owner, and read only
// two tiny byte ranges through the same endpoints used by mpv.
func TestPublicLive(t *testing.T) {
	id := os.Getenv("TATER_TEST_YOUTUBE_PLAYLIST")
	if id == "" {
		t.Skip("set TATER_TEST_YOUTUBE_PLAYLIST to probe a public playlist")
	}
	require.True(t, publicPlaylistID.MatchString(id))
	cfg := &config.Config{}
	cfg.Metadata.RootPath = t.TempDir()
	cfg.Players.Paired = []config.PlayerConfig{{ID: "probe", TokenHash: hashTaterSecret("probe"), LastSeenAt: time.Now().UTC().Format(time.RFC3339)}}
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	require.NoError(t, writeTaterJSON(s.publicAccessPath(), publicAccessLibrary{Playlists: []publicPlaylist{{ID: id, Title: "Probe"}}}))
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	s.setupPublicAccessPlayers(app.Group("/api"))
	get := func(path, span string) (int, []byte) {
		req := httptest.NewRequest("GET", "/api/v1/player/public-access/"+id+"/"+path, nil)
		req.Header.Set("Authorization", "Bearer probe")
		if span != "" {
			req.Header.Set("Range", span)
		}
		resp, err := app.Test(req, 50000)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		require.NoError(t, err)
		return resp.StatusCode, b
	}
	status, body := get("items", "")
	require.Equal(t, 200, status, string(body))
	var result testAPIResponse[struct {
		Items []publicItem `json:"items"`
	}]
	require.NoError(t, json.Unmarshal(body, &result))
	require.NotEmpty(t, result.Data.Items)
	t.Logf("%d videos", len(result.Data.Items))
	for _, item := range result.Data.Items[:min(len(result.Data.Items), 4)] {
		code, _ := get(item.ID+"/resolve?quality=360", "")
		if code != 200 {
			t.Logf("unavailable %s (%d)", item.ID, code)
			continue
		}
		ok := true
		for _, span := range []string{"bytes=0-63", "bytes=100000-100063"} {
			code, video := get(item.ID+"/stream?quality=360", span)
			t.Logf("%s %s status %d size %d", item.ID, span, code, len(video))
			if code != 206 || len(video) != 64 {
				ok = false
				break
			}
		}
		if ok {
			if os.Getenv("TATER_TEST_PUBLIC_MPV") == "1" {
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				require.NoError(t, err)
				go func() { _ = app.Listener(ln) }()
				defer app.Shutdown()
				ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
				defer cancel()
				src := "http://" + ln.Addr().String() + "/api/v1/player/public-access/" + id + "/" + item.ID + "/stream?quality=360"
				out, err := exec.CommandContext(ctx, "mpv", "--no-config", "--load-scripts=no", "--vo=null", "--ao=null", "--start=15", "--length=1", "--cache=no", "--ytdl=no", "--http-header-fields=Authorization: Bearer probe", src).CombinedOutput()
				require.NoError(t, err, string(out))
				require.Contains(t, string(out), "VO: [null]")
				t.Log("Decoded the server stream in mpv starting at 15 seconds")
			}
			return
		}
	}
	t.Fatal("no seekable video")
}
