package api

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
)

// Only store the ID. Build all upstream URLs on the server.
type publicPlaylist struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type publicAccessLibrary struct {
	Revision  uint64           `json:"revision"`
	Playlists []publicPlaylist `json:"playlists"`
}

var publicPlaylistID = regexp.MustCompile("^[a-zA-Z0-9_-]{10,128}$")

func youtubePlaylistID(input string) string {
	raw := strings.TrimSpace(input)
	if len(raw) > 4096 {
		return ""
	}
	if !publicPlaylistID.MatchString(raw) {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
			return ""
		}
		switch strings.ToLower(u.Hostname()) {
		case "youtube.com", "www.youtube.com", "music.youtube.com", "m.youtube.com", "youtu.be":
		default:
			return ""
		}
		raw = u.Query().Get("list")
		if !publicPlaylistID.MatchString(raw) {
			return ""
		}
	}
	return raw
}

func (s *Server) setupPublicAccessPlayers(api fiber.Router) {
	players := api.Group("/v1/player/public-access", func(c *fiber.Ctx) error {
		cfg, token, ok := s.taterAuthorizedConfig(c)
		if !ok {
			return nil
		}
		player, ok := findTaterPlayerByToken(cfg, token)
		if !ok {
			return RespondUnauthorized(c, "Pair this player first", "")
		}
		c.Locals("publicPlayer", player.ID)
		c.Set("Cache-Control", "private, no-store")
		return c.Next()
	})
	players.Get("/", s.handlePublicAccess)
	players.Get("/:playlist/items", s.publicItems)
	players.Get("/:playlist/:video/resolve", s.publicResolve)
	players.Get("/:playlist/:video/stream", s.publicStream)
}

func (s *Server) publicAccessPath() string {
	return filepath.Join(filepath.Dir(taterLocalLibraryDataDir(s.configManager.GetConfig())), "public-access.json")
}

func (s *Server) publicLibrary() (publicAccessLibrary, error) {
	current := publicAccessLibrary{Playlists: []publicPlaylist{}}
	raw, err := os.ReadFile(s.publicAccessPath())
	if errors.Is(err, os.ErrNotExist) {
		return current, nil
	}
	if err != nil || json.Unmarshal(raw, &current) != nil || current.Playlists == nil {
		return publicAccessLibrary{}, errors.New("cannot read playlists")
	}
	return current, nil
}

func (s *Server) handlePublicAccess(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	s.publicAccessMu.Lock()
	defer s.publicAccessMu.Unlock()
	current, err := s.publicLibrary()
	if err != nil {
		return RespondInternalError(c, "Cannot read YouTube playlists", "")
	}
	if c.Method() != fiber.MethodPost {
		if c.Locals("publicPlayer") != nil {
			return RespondSuccess(c, current)
		}
		return s.publicDashboard(c, current)
	}
	var next publicAccessLibrary
	if len(c.Body()) > 1<<20 || json.Unmarshal(c.Body(), &next) != nil || next.Playlists == nil || len(next.Playlists) > 250 {
		return RespondBadRequest(c, "Send a list of up to 250 playlists", "")
	}
	if current.Revision != next.Revision {
		return RespondError(c, 409, "STALE", "Playlists changed elsewhere. Reload before saving.", "")
	}
	seen := make(map[string]bool)
	for i := range next.Playlists {
		p := &next.Playlists[i]
		p.ID = youtubePlaylistID(p.ID)
		if p.ID == "" {
			return RespondBadRequest(c, "Paste a YouTube playlist link containing list= or enter the playlist ID", "")
		}
		if seen[p.ID] {
			return RespondBadRequest(c, "This YouTube playlist is already on the server", "")
		}
		seen[p.ID] = true
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || utf8.RuneCountInString(p.Title) > 100 || strings.IndexFunc(p.Title, unicode.IsControl) >= 0 {
			return RespondBadRequest(c, "Give each playlist a name of up to 100 characters", "")
		}
	}
	next.Revision++
	if err := writeTaterJSON(s.publicAccessPath(), next); err != nil {
		return RespondInternalError(c, "Cannot save YouTube playlists. Check server storage.", "")
	}
	return s.publicDashboard(c, next)
}
