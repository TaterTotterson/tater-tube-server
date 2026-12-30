package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/sync/singleflight"
)

type publicItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}
type publicMedia struct {
	items      []publicItem
	url, agent string
	expires    time.Time
}
type publicVideoCache struct {
	mu        sync.Mutex
	pending   singleflight.Group
	entries   map[string]publicMedia
	slots     chan struct{}
	transport http.RoundTripper
}

var youtubeVideoID = regexp.MustCompile("^[A-Za-z0-9_-]{11}$")
var publicByteRange = regexp.MustCompile("^bytes=([0-9]+-[0-9]*|-[0-9]+)$")

func (s *Server) publicDashboard(c *fiber.Ctx, lib publicAccessLibrary) error {
	_, yt := exec.LookPath("yt-dlp")
	_, js := exec.LookPath("deno")
	return RespondSuccess(c, struct {
		publicAccessLibrary
		Resolver bool `json:"resolver"`
		Runtime  bool `json:"runtime"`
	}{lib, yt == nil, js == nil})
}

// Share concurrent channel changes across players and bound subprocess count.
// Only selection metadata and short-lived upstream links are cached.
func (v *publicVideoCache) fetch(key string, refresh bool, load func(context.Context) (publicMedia, error)) (publicMedia, error) {
	value, err, _ := v.pending.Do(key, func() (any, error) {
		v.mu.Lock()
		if v.entries == nil {
			v.entries = make(map[string]publicMedia)
			v.slots = make(chan struct{}, 3)
		}
		hit := v.entries[key]
		v.mu.Unlock()
		if !refresh && time.Now().Before(hit.expires) {
			return hit, nil
		}
		select {
		case v.slots <- struct{}{}:
			defer func() { <-v.slots }()
		default:
			return nil, errors.New("server busy")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		next, err := load(ctx)
		if err != nil {
			return nil, err
		}
		next.expires = time.Now().Add(15 * time.Minute)
		v.mu.Lock()
		defer v.mu.Unlock()
		if len(v.entries) >= 512 {
			for id, entry := range v.entries {
				if time.Now().After(entry.expires) {
					delete(v.entries, id)
				}
			}
			if len(v.entries) >= 512 {
				for id := range v.entries {
					delete(v.entries, id)
					break
				}
			}
		}
		v.entries[key] = next
		return next, nil
	})
	if err != nil {
		return publicMedia{}, err
	}
	return value.(publicMedia), nil
}

func publicLookup(ctx context.Context, dst any, args ...string) error {
	base := []string{"--ignore-config", "--no-warnings", "--socket-timeout", "10", "--retries", "1", "--dump-single-json"}
	cmd := exec.CommandContext(ctx, "yt-dlp", append(base, args...)...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(out, 16<<20))
	_ = out.Close()
	if e := cmd.Wait(); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func (s *Server) publicList(c *fiber.Ctx, refresh bool) ([]publicItem, error) {
	id := strings.Clone(c.Params("playlist"))
	lib, err := s.publicLibrary()
	if err != nil {
		return nil, err
	}
	for _, p := range lib.Playlists {
		if !publicPlaylistID.MatchString(id) || id != p.ID {
			continue
		}
		result, err := s.publicVideo.fetch("list:"+id, refresh, func(ctx context.Context) (publicMedia, error) {
			var data struct {
				Entries []publicItem `json:"entries"`
			}
			if err := publicLookup(ctx, &data, "--flat-playlist", "--playlist-end", "500", "--", "https://www.youtube.com/playlist?list="+id); err != nil {
				return publicMedia{}, err
			}
			var items []publicItem
			for _, item := range data.Entries {
				if !youtubeVideoID.MatchString(item.ID) || item.Title == "[Private video]" || item.Title == "[Deleted video]" {
					continue
				}
				if item.Title == "" {
					item.Title = item.ID
				}
				items = append(items, item)
			}
			if len(items) == 0 {
				return publicMedia{}, errors.New("empty playlist")
			}
			return publicMedia{items: items}, nil
		})
		return result.items, err
	}
	return nil, errPlaylistMissing
}

var errPlaylistMissing = errors.New("playlist removed")

func (s *Server) publicItems(c *fiber.Ctx) error {
	items, err := s.publicList(c, c.Query("refresh") == "1")
	if errors.Is(err, errPlaylistMissing) {
		return RespondNotFound(c, "Refresh your YouTube playlists", "")
	}
	if err != nil {
		return RespondServiceUnavailable(c, "Server could not open this YouTube playlist", "")
	}
	return RespondSuccess(c, fiber.Map{"items": items})
}

func allowedPublicVideo(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".googlevideo.com")
}

func (s *Server) publicSource(c *fiber.Ctx, force bool) (publicMedia, string, error) {
	vid := strings.Clone(c.Params("video"))
	if !youtubeVideoID.MatchString(vid) {
		return publicMedia{}, "", errPlaylistMissing
	}
	items, err := s.publicList(c, false)
	if err != nil {
		return publicMedia{}, "", err
	}
	title := ""
	for _, i := range items {
		if i.ID == vid {
			title = i.Title
			break
		}
	}
	if title == "" {
		return publicMedia{}, "", errPlaylistMissing
	}
	quality := "360"
	switch c.Query("quality") {
	case "480":
		quality = "480"
	case "best":
		quality = "1080"
	}
	src, err := s.publicVideo.fetch("video:"+vid+":"+quality, force, func(ctx context.Context) (publicMedia, error) {
		var data struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"http_headers"`
		}
		// A single progressive MP4 preserves mpv seeking and TV channel offsets.
		format := "best[protocol=https][ext=mp4][vcodec^=avc1][acodec^=mp4a][height<=" + quality + "]"
		if err := publicLookup(ctx, &data, "--no-playlist", "--check-formats", "--format", format, "--", "https://www.youtube.com/watch?v="+vid); err != nil {
			return publicMedia{}, err
		}
		u, err := url.Parse(data.URL)
		if err != nil || !allowedPublicVideo(u) {
			return publicMedia{}, errors.New("invalid video source")
		}
		return publicMedia{url: data.URL, agent: data.Headers["User-Agent"]}, nil
	})
	return src, title, err
}
func (s *Server) publicResolve(c *fiber.Ctx) error {
	_, _, err := s.publicSource(c, false)
	if err != nil {
		return RespondServiceUnavailable(c, "Server could not open this YouTube video", "")
	}
	return RespondSuccess(c, fiber.Map{"ready": true})
}

type publicReader struct {
	io.ReadCloser
	tracker *StreamTracker
	id      string
	cancel  context.CancelFunc
}

func (r *publicReader) Read(p []byte) (int, error) {
	n, e := r.ReadCloser.Read(p)
	if r.tracker != nil {
		r.tracker.UpdateProgress(r.id, int64(n))
	}
	return n, e
}
func (r *publicReader) Close() error {
	r.cancel()
	if r.tracker != nil {
		r.tracker.Remove(r.id)
	}
	return r.ReadCloser.Close()
}

// Limit the wait for an upstream response without timing out normal playback.
var publicVideoTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	return transport
}()

func (s *Server) publicStream(c *fiber.Ctx) error {
	requested := strings.Clone(c.Get("Range"))
	if requested != "" && !publicByteRange.MatchString(requested) {
		return c.SendStatus(416)
	}
	transport := s.publicVideo.transport
	if transport == nil {
		transport = publicVideoTransport
	}
	client := http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || !allowedPublicVideo(req.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	for attempt := 0; attempt < 2; attempt++ {
		src, title, err := s.publicSource(c, attempt == 1)
		if err != nil {
			return c.SendStatus(503)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		req, err := http.NewRequestWithContext(ctx, c.Method(), src.url, nil)
		if err != nil {
			cancel()
			return c.SendStatus(502)
		}
		// Construct a fresh request. Never forward a player token or cookies.
		req.Header.Set("Accept-Encoding", "identity")
		if requested != "" {
			req.Header.Set("Range", requested)
		}
		if src.agent != "" {
			req.Header.Set("User-Agent", src.agent)
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			return c.SendStatus(502)
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			resp.Body.Close()
			cancel()
			if attempt == 0 && (resp.StatusCode == 403 || resp.StatusCode == 410) {
				continue
			}
			if resp.StatusCode == 416 {
				return c.SendStatus(416)
			}
			return c.SendStatus(502)
		}
		c.Status(resp.StatusCode)
		c.Set("Content-Type", "video/mp4")
		c.Set("X-Content-Type-Options", "nosniff")
		for _, h := range []string{"Accept-Ranges", "Content-Range", "Content-Length"} {
			if v := resp.Header.Get(h); v != "" {
				c.Set(h, v)
			}
		}
		if c.Method() == "HEAD" {
			resp.Body.Close()
			cancel()
			return nil
		}
		stream := &publicReader{ReadCloser: resp.Body, cancel: cancel, tracker: s.streamTracker}
		if stream.tracker != nil {
			stream.id = stream.tracker.Add(title, "YouTube", "", c.IP(), c.Get("User-Agent"), resp.ContentLength)
			stream.tracker.SetPlayerID(stream.id, c.Locals("publicPlayer").(string))
			stream.tracker.SetCancelFunc(stream.id, cancel)
		}
		if c.Query("retro_output") == xboxRetroFormat {
			if requested != "" || s.configManager == nil {
				_ = stream.Close()
				return c.SendStatus(400)
			}
			format := xboxVideoFormat(c.Query("retro_quality"), c.Query("retro_display"), c.Query("retro_codec"))
			out, err := xboxPublic(ctx, effectiveFFmpegPath(s.configManager.GetConfig().Transcoding.FFmpegPath), stream, format)
			if err != nil {
				return c.SendStatus(503)
			}
			c.Response().Header.Del("Content-Length")
			c.Response().Header.Del("Accept-Ranges")
			c.Set("Content-Type", "video/x-msvideo")
			c.Set("X-Tater-Output", format)
			return c.SendStream(out)
		}
		if c.Query("retro_output") == "switch-mpegts-v1" {
			if requested != "" || s.configManager == nil {
				_ = stream.Close()
				return c.SendStatus(400)
			}
			cfg := s.configManager.GetConfig()
			if cfg == nil {
				_ = stream.Close()
				return c.SendStatus(503)
			}
			profile := transcodeProfiles["hdmi_720p"]
			args := buildFFmpegTranscodeArgsWithOptions(cfg.Transcoding, profile,
				"none", transcodeCodecH264, transcodeOutputOptions{})
			out, err := publicFFmpeg(ctx, effectiveFFmpegPath(cfg.Transcoding.FFmpegPath), stream, args)
			if err != nil {
				return c.SendStatus(503)
			}
			c.Response().Header.Del("Content-Length")
			c.Response().Header.Del("Accept-Ranges")
			c.Set("Content-Type", "video/mp2t")
			c.Set("X-Tater-Transcode-Profile", "hdmi_720p")
			c.Set("X-Tater-Output", "switch-mpegts-v1")
			if stream.tracker != nil {
				stream.tracker.SetTranscodingInfo(stream.id, "hdmi_720p", "Switch Public Access",
					"none", "", "h264", false)
			}
			return c.SendStream(out)
		}
		return c.SendStream(stream, int(resp.ContentLength))
	}
	return c.SendStatus(502)
}
