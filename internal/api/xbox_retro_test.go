package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestXboxMediaBrowseKeepsPlaybackAndArtworkLinks(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.DefaultConfig(tmp)
	cfg.Metadata.RootPath = filepath.Join(tmp, "metadata")
	cfg.Database.Path = filepath.Join(tmp, "test.db")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{filepath.Join(tmp, "offline")},
	}}
	const token = "xbox-test-player"
	cfg.Players.Paired = []config.PlayerConfig{{
		ID: "xbox", TokenHash: hashTaterSecret(token), LastSeenAt: time.Now().UTC().Format(time.RFC3339),
	}}
	path := "Example Film/Example Film.mkv"
	id := taterLocalPlayStateID("movies", 0, path)
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), taterLocalLibraryIndex{
		Schema: taterLocalLibraryIndexSchema, ConfigFingerprint: taterLocalLibraryFingerprint(cfg),
		Files: []taterLocalLibraryFileIndex{{
			Key: taterLocalLibraryFileKey("movies", 0, path), CategoryID: "movies",
			Path: path, Title: "Example Film", Description: "Full metadata", DurationSeconds: 3600,
		}},
	}))
	require.NoError(t, writeTaterJSON(taterPlayStateStorePath(cfg), taterPlayStateStore{
		Items: map[string]taterPlayState{id: {
			ID: id, Title: "Example Film", MediaType: "movie", CategoryID: "local:movies",
			Path: path, PositionMS: 90_000, UpdatedAt: time.Now(),
		}},
	}))
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Get("/api/tater/usenet/items", s.handleTaterUsenetItems)
	app.Get("/api/tater/playstate/continue", s.handleTaterPlayStateContinue)

	for _, endpoint := range []string{
		"/api/tater/usenet/items?category_id=local%3Amovies&xbox_browse=1",
		"/api/tater/playstate/continue?xbox_browse=1",
	} {
		req := httptest.NewRequest("GET", endpoint, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := app.Test(req)
		require.NoError(t, err)
		require.Equal(t, 200, resp.StatusCode)
		var payload testAPIResponse[struct{ Items []xboxMediaBrowseRow }]
		err = json.NewDecoder(resp.Body).Decode(&payload)
		resp.Body.Close()
		require.NoError(t, err)
		require.Len(t, payload.Data.Items, 1)
		row := payload.Data.Items[0]
		require.Equal(t, "Example Film", row.Title)
		require.Equal(t, 90.0, row.ViewOffsetSec)
		require.Equal(t, 3600.0, row.DurationSeconds)

		stream, err := url.Parse(row.StreamURL)
		require.NoError(t, err)
		require.False(t, stream.IsAbs())
		require.Equal(t, "/api/tater/local/stream", stream.Path)
		require.Equal(t, path, taterLocalPathFromQuery(stream.Query()))
		require.NotContains(t, stream.Query(), "player_token")
		poster, err := url.Parse(row.Poster)
		require.NoError(t, err)
		require.False(t, poster.IsAbs())
		require.Equal(t, "/api/v1/player/artwork/local", poster.Path)
		require.Equal(t, path, poster.Query().Get("path"))
		require.NotContains(t, poster.Query(), "player_token")
	}
}

func TestTubeTVBrowseDoesNotRequireNewznab(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.DefaultConfig(tmp)
	cfg.Metadata.RootPath = filepath.Join(tmp, "metadata")
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{
		ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{tmp},
	}}
	cfg.TubeTV.Enabled = boolPtr(true)
	cfg.TubeTV.AutoChannels = boolPtr(false)
	cfg.Newznab.Enabled = boolPtr(false)
	const token = "tv-player-test"
	cfg.Players.Paired = []config.PlayerConfig{{
		ID: "tv-player", TokenHash: hashTaterSecret(token),
	}}
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Get("/api/tater/usenet/items", s.handleTaterUsenetItems)
	for _, endpoint := range []string{
		"/api/tater/usenet/items?category_id=tube-tv",
		"/api/tater/usenet/items?category_id=tube-tv&xbox_browse=1",
	} {
		req := httptest.NewRequest("GET", endpoint, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := app.Test(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var payload testAPIResponse[struct {
			Title string               `json:"title"`
			Items []xboxMediaBrowseRow `json:"items"`
		}]
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&payload))
		require.NoError(t, resp.Body.Close())
		require.Equal(t, "Tube TV", payload.Data.Title)
		require.Empty(t, payload.Data.Items)
	}

	items := taterTVUsenetItems([]taterTVChannel{{
		Number: "03", Title: "Movies", StreamURL: "http://server/playlist.m3u8",
	}})
	require.Len(t, items, 1)
	require.Equal(t, "03  Movies", items[0].Title)
	require.Equal(t, "http://server/playlist.m3u8", items[0].StreamURL)
}

func TestXboxVideoProfileNegotiation(t *testing.T) {
	for _, tc := range []struct {
		quality, display, codec, want string
	}{
		{"", "wide", "mpeg4", xboxRetroFormat},
		{"dvd", "", "", xboxXvidStandard},
		{"dvd", "wide", "", xboxXvidWide},
		{"dvd", "", "mpeg4", xboxXvidStandard},
		{"dvd", "wide", "mpeg4", xboxXvidWide},
	} {
		if got := xboxVideoFormat(tc.quality, tc.display, tc.codec); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestXboxHDRToSDRFilterPrecedesConsoleScaling(t *testing.T) {
	for _, format := range []string{xboxRetroFormat, xboxXvidWide} {
		args := xboxArgsWithToneMap("hdr.mkv", 0, 0, format, "hdr10", "zscale")
		filterIndex := -1
		for i, arg := range args {
			if arg == "-vf" {
				filterIndex = i + 1
				break
			}
		}
		require.Greater(t, filterIndex, 0)
		filter := args[filterIndex]
		require.Contains(t, filter, "tonemap=tonemap=mobius")
		require.Less(t, strings.Index(filter, "tonemap=tonemap=mobius"), strings.Index(filter, "fps="))
		require.Contains(t, filter, "zscale=p=bt709:t=bt709:m=bt709:r=tv")
		require.Contains(t, strings.Join(args, " "), "-color_primaries bt709 -color_trc bt709 -colorspace bt709")
		require.Contains(t, strings.Join(args, " "), "-color_range tv")
	}
	require.NotContains(t, strings.Join(xboxArgs("sdr.mkv", 0, 0, xboxXvidWide), " "), "tonemap")
	require.NotContains(t, strings.Join(xboxArgsWithToneMap("music.flac", 0, 0, xboxAudioFormat, "hdr10", "zscale"), " "), "tonemap")
}

func TestXboxHDRSourceIsDetectedBeforeStreaming(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || effectiveFFprobePath(ffmpeg) == "" {
		t.Skip("ffmpeg and ffprobe required")
	}
	input := filepath.Join(t.TempDir(), "hdr.mkv")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "color=c=0x405f80:size=64x64:rate=1", "-frames:v", "1", "-pix_fmt", "yuv420p10le",
		"-c:v", "libx265", "-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc",
		input).CombinedOutput()
	if err != nil {
		t.Skipf("HEVC HDR fixture unavailable: %v %s", err, out)
	}
	info, err := probeTaterPlaybackMediaCached(t.Context(), &config.Config{Transcoding: config.TranscodingConfig{FFmpegPath: ffmpeg}}, input)
	require.NoError(t, err)
	require.Equal(t, "hdr10", info.VideoRange)
	sourceRange, filter, err := xboxToneMapPlan(t.Context(), ffmpeg, input)
	if taterToneMapFilterForFFmpeg(t.Context(), ffmpeg, "hdr10") == "" {
		require.ErrorContains(t, err, "HDR-to-SDR conversion is unavailable")
		return
	}
	require.NoError(t, err)
	require.Equal(t, "hdr10", sourceRange)
	require.NotEmpty(t, filter)
}

func TestRetroXboxStreams(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	input := filepath.Join(t.TempDir(), "bars.mkv")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "color=red:size=360x240:rate=24", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "1", "-vf", "setsar=32/27", "-c:v", "ffv1", "-c:a", "pcm_s16le", input).CombinedOutput(); err != nil {
		t.Fatalf("create fixture %v %s", err, out)
	}
	t.Run("Xbox Stream uses the authenticated virtual file", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != "/api/files/stream" || q.Get("path") != "demo/fixture.mkv" ||
				q.Get("player_token") != "fixture-token" || q.Get(taterInternalTranscodeInputQuery) != "1" ||
				q.Has("retro_output") {
				t.Error("Invalid virtual input request")
				http.Error(w, "Invalid input", http.StatusBadRequest)
				return
			}
			http.ServeFile(w, r, input)
		}))
		defer upstream.Close()
		u, err := url.Parse(upstream.URL)
		require.NoError(t, err)
		port, err := strconv.Atoi(u.Port())
		require.NoError(t, err)
		cfg := config.DefaultConfig(t.TempDir())
		cfg.Server.Port, cfg.Transcoding.FFmpegPath = port, ffmpeg
		handler := &StreamHandler{configGetter: func() *config.Config { return cfg }}
		req := httptest.NewRequest(http.MethodGet, "/api/files/stream?path=demo%2Ffixture.mkv&retro_output=xbox-avi-v1&retro_quality=dvd&retro_codec=mpeg4", nil)
		req.Header.Set("Authorization", "Bearer fixture-token")
		w := httptest.NewRecorder()
		handler.serveXboxVirtual(w, req, nil)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, xboxXvidStandard, w.Header().Get("X-Tater-Output"))
		require.True(t, bytes.HasPrefix(w.Body.Bytes(), []byte("RIFF")))
		require.Contains(t, w.Body.String(), "01wb")
	})
	for _, profile := range []string{xboxRetroFormat, xboxAudioFormat, xboxXvidStandard, xboxXvidWide} {
		w := httptest.NewRecorder()
		xboxLocal(w, httptest.NewRequest("GET", "/", nil), ffmpeg, input, profile)
		data := w.Body.Bytes()
		if w.Code != 200 || w.Header().Get("X-Tater-Output") != profile {
			t.Fatal(w.Code)
		}
		if profile == xboxAudioFormat {
			if len(data) != 192000 {
				t.Fatalf("pcm bytes %d", len(data))
			}
			continue
		}
		start := bytes.Index(data, []byte("movi"))
		if start < 0 || string(data[:4]) != "RIFF" {
			t.Fatal("missing AVI header")
		}
		codec := xboxVideoCodec(profile)
		if codec == "mpeg4" {
			if !bytes.Contains(data[:start], []byte("XVID")) {
				t.Fatal("missing XVID tag")
			}
			cmd := exec.Command(ffmpeg, "-loglevel", "error", "-f", "avi", "-i", "pipe:0", "-frames:v", "1",
				"-pix_fmt", "rgb24", "-threads:v", "1", "-f", "rawvideo", "pipe:1")
			cmd.Stdin = bytes.NewReader(data)
			pixels, err := cmd.Output()
			if err != nil || len(pixels) != 720*480*3 {
				t.Fatalf("Xvid decoded frame %d bytes: %v", len(pixels), err)
			}
			red := func(y int) bool {
				pixel := pixels[(y*720+360)*3:]
				return pixel[0] > 195 && pixel[1] < 40 && pixel[2] < 40
			}
			if !red(68) || !red(411) || red(52) != (profile == xboxXvidWide) || red(427) != (profile == xboxXvidWide) {
				t.Fatalf("%s lost the source's 16:9 display aspect", profile)
			}
		}
		frames, samples := 0, 0
		for pos := start + 4; pos+8 <= len(data); {
			size := int(binary.LittleEndian.Uint32(data[pos+4:]))
			switch string(data[pos : pos+4]) {
			case "00dc", "00db":
				if profile == xboxRetroFormat {
					if size != 320*240*2 {
						t.Fatalf("frame size %d", size)
					}
					if frames == 0 {
						pixels := data[pos+8 : pos+8+size]
						red := func(y int) bool {
							return binary.LittleEndian.Uint16(pixels[(y*320+160)*2:])&0x7c00 > 0x6000
						}
						if red(26) || !red(34) || !red(205) || red(213) {
							t.Fatal("legacy AVI did not letterbox the anamorphic source to 16:9")
						}
					}
				}
				frames++
			case "01wb":
				samples += size
			}
			pos += 8 + size + size%2
		}
		if frames != 24 || samples != 192000 {
			t.Fatalf("%d frames %d bytes", frames, samples)
		}
	}
}
