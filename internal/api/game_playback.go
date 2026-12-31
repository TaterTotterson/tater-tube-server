package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
)

const (
	gamePlaybackTimeout   = 90 * time.Second
	gamePlaybackRetention = 5 * time.Minute
	maxGamePlaybackTime   = 31 * 24 * time.Hour
)

var gamePlaybackSessionID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type gamePlaybackReport struct {
	SessionID           string `json:"session_id"`
	StartedAtMS         int64  `json:"started_at_ms"`
	State               string `json:"state"`
	GameID              string `json:"game_id"`
	Title               string `json:"title"`
	System              string `json:"system"`
	ElapsedSeconds      int64  `json:"elapsed_seconds"`
	XboxTitleID         string `json:"xbox_title_id,omitempty"`
	SwitchApplicationID string `json:"switch_application_id,omitempty"`
}

func playbackSessionKey(player string, report gamePlaybackReport) string {
	session := sha256.Sum256([]byte(player + "\x00" + report.SessionID + "\x00" +
		strconv.FormatInt(report.StartedAtMS, 10) + "\x00" + report.GameID))
	return hex.EncodeToString(session[:])
}

func (s *Server) resolveXbox360Playback(report *gamePlaybackReport) bool {
	if report.XboxTitleID == "" {
		return true
	}
	if report.System != "xbox360" || len(report.XboxTitleID) != 8 {
		return false
	}
	value, err := strconv.ParseUint(report.XboxTitleID, 16, 32)
	if err != nil || value == 0 {
		return false
	}
	idx, dir := s.games.Snapshot()
	if idx != nil && dir == s.gameDir() {
		for _, game := range idx.Catalog.Games {
			if game.System == "xbox360" && game.XboxTitleID == uint32(value) {
				report.GameID, report.Title = game.ID, game.Title
				return true
			}
		}
	}
	upper := strings.ToUpper(report.XboxTitleID)
	sum := sha256.Sum256([]byte("xbox360:" + upper))
	report.GameID = hex.EncodeToString(sum[:])
	if report.Title == "" {
		report.Title = "Xbox 360 " + upper
	}
	return true
}

func (s *Server) resolveSwitchPlayback(report *gamePlaybackReport) bool {
	if report.SwitchApplicationID == "" {
		return true
	}
	if report.System != "switch" || len(report.SwitchApplicationID) != 16 {
		return false
	}
	applicationID, err := strconv.ParseUint(report.SwitchApplicationID, 16, 64)
	if err != nil || applicationID == 0 {
		return false
	}
	idx, dir := s.games.Snapshot()
	if idx != nil && dir == s.gameDir() {
		for _, game := range idx.Catalog.Games {
			if id, ok := gamelibrary.SwitchBaseApplicationID(game); ok && id == applicationID {
				report.GameID, report.Title = game.ID, game.Title
				return true
			}
		}
	}
	upper := strings.ToUpper(report.SwitchApplicationID)
	sum := sha256.Sum256([]byte("switch:" + upper))
	report.GameID = hex.EncodeToString(sum[:])
	if report.Title == "" {
		report.Title = "Switch " + upper
	}
	return true
}

func (r gamePlaybackReport) valid() bool {
	_, idErr := hex.DecodeString(r.GameID)
	return gamePlaybackSessionID.MatchString(r.SessionID) && r.StartedAtMS > 0 &&
		(r.State == "playing" || r.State == "stopped") &&
		len(r.GameID) == 64 && idErr == nil &&
		r.Title != "" && len(r.Title) <= 1024 && len(r.System) <= 64 &&
		strings.IndexFunc(r.Title+r.System, unicode.IsControl) < 0 &&
		r.ElapsedSeconds >= 0 && r.ElapsedSeconds <= int64(maxGamePlaybackTime/time.Second)
}

type gamePlaybackSession struct {
	gamePlaybackReport
	lastSeen    time.Time
	playStarted time.Time
}

type gamePlaybackTracker struct {
	mu       sync.Mutex
	sessions map[string]gamePlaybackSession
}

// Keep recent stops so a delayed heartbeat cannot bring back an ended game.
func (t *gamePlaybackTracker) update(player string, report gamePlaybackReport, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sessions == nil {
		t.sessions = make(map[string]gamePlaybackSession)
	}
	for id, session := range t.sessions {
		if now.Sub(session.lastSeen) >= gamePlaybackRetention {
			delete(t.sessions, id)
		}
	}
	current, exists := t.sessions[player]
	sameSession := exists && current.SessionID == report.SessionID
	if exists && ((!sameSession && report.StartedAtMS <= current.StartedAtMS) ||
		(sameSession && (report.StartedAtMS != current.StartedAtMS || current.State == "stopped"))) {
		return false
	}

	started := now.Add(-time.Duration(report.ElapsedSeconds) * time.Second)
	if sameSession && current.playStarted.Before(started) {
		started = current.playStarted
	}
	t.sessions[player] = gamePlaybackSession{report, now, started}
	return true
}

// Keep game sessions in the same durable activity history as video playback.
// A stable ID lets heartbeats update one row instead of creating duplicates.
func (s *Server) recordGameActivity(playerID, playerName string, report gamePlaybackReport, started, now time.Time) {
	if s.streamTracker == nil {
		return
	}
	if started.IsZero() {
		started = now.Add(-time.Duration(report.ElapsedSeconds) * time.Second)
	}
	status := "Playing"
	if report.State == "stopped" {
		status = "Completed"
	}
	s.streamTracker.RecordPlayback(nzbfilesystem.ActiveStream{
		ID:            "game-" + playbackSessionKey(playerID, report),
		FilePath:      report.Title,
		MediaTitle:    report.Title,
		Source:        "Game",
		GameID:        report.GameID,
		GameSystem:    report.System,
		PlayerID:      playerID,
		UserName:      playerName,
		StartedAt:     started,
		LastActivity:  now,
		Status:        status,
		PlayedSeconds: report.ElapsedSeconds,
	})
}

func (t *gamePlaybackTracker) active(player string, now time.Time) (gamePlaybackSession, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	session, ok := t.sessions[player]
	return session, ok && session.State == "playing" && now.Sub(session.lastSeen) < gamePlaybackTimeout
}

func (t *gamePlaybackTracker) stopPlayer(player string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if session, ok := t.sessions[player]; ok {
		session.State = "stopped"
		session.lastSeen = now
		t.sessions[player] = session
	}
}

type activeGame struct {
	SessionID      string `json:"session_id"`
	PlayerID       string `json:"player_id"`
	PlayerName     string `json:"player_name"`
	Title          string `json:"title"`
	System         string `json:"system"`
	SystemLabel    string `json:"system_label"`
	ArtworkID      string `json:"artwork_id,omitempty"`
	ElapsedSeconds int64  `json:"elapsed_seconds"`
}

func (s *Server) handleGamePlaybackReport(c *fiber.Ctx) error {
	cfg, token, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	player, ok := findTaterPlayerByToken(cfg, token)
	if !ok {
		return RespondUnauthorized(c, "Pair player", "")
	}
	var report gamePlaybackReport
	if len(c.Body()) > 4096 || c.BodyParser(&report) != nil {
		return RespondBadRequest(c, "Invalid game playback report", "")
	}
	report.Title = strings.TrimSpace(report.Title)
	report.System = strings.TrimSpace(report.System)
	report.GameID = strings.ToLower(report.GameID)
	if !s.resolveXbox360Playback(&report) || !s.resolveSwitchPlayback(&report) || !report.valid() {
		return RespondBadRequest(c, "Invalid game playback report", "")
	}
	if err := s.games.RecordPlayback(report.GameID, playbackSessionKey(player.ID, report), report.ElapsedSeconds); err != nil {
		return RespondInternalError(c, "Failed to save game play history", err.Error())
	}
	now := time.Now()
	previous, wasPlaying := s.gamePlayback.active(player.ID, now)
	if !s.gamePlayback.update(player.ID, report, now) {
		return c.SendStatus(fiber.StatusNoContent)
	}
	if report.State == "playing" && s.streamTracker != nil {
		s.streamTracker.SetPlayerPlaybackPresence(nzbfilesystem.ActiveStream{PlayerID: player.ID}, false)
	}
	playerName := taterPlayerDisplayName(player)
	if wasPlaying && playbackSessionKey(player.ID, previous.gamePlaybackReport) != playbackSessionKey(player.ID, report) {
		previous.State = "stopped"
		previous.ElapsedSeconds = int64(min(now.Sub(previous.playStarted), maxGamePlaybackTime) / time.Second)
		s.recordGameActivity(player.ID, playerName, previous.gamePlaybackReport, previous.playStarted, now)
	}
	started := now.Add(-time.Duration(report.ElapsedSeconds) * time.Second)
	if session, active := s.gamePlayback.active(player.ID, now); active {
		started = session.playStarted
	}
	s.recordGameActivity(player.ID, playerName, report, started, now)
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *Server) handleActiveGames(c *fiber.Ctx) error {
	active := make([]activeGame, 0)
	c.Set("Cache-Control", "private, no-store")
	cfg := s.configManager.GetConfig()
	if cfg == nil {
		return RespondSuccess(c, active)
	}
	idx, dir := s.games.Snapshot()
	now := time.Now()
	for _, player := range cfg.Players.Paired {
		if player.RevokedAt != "" {
			continue
		}
		session, ok := s.gamePlayback.active(player.ID, now)
		if !ok {
			continue
		}
		game := activeGame{
			SessionID:      session.SessionID,
			PlayerID:       player.ID,
			PlayerName:     taterPlayerDisplayName(&player),
			Title:          session.Title,
			System:         session.System,
			ElapsedSeconds: int64(min(now.Sub(session.playStarted), maxGamePlaybackTime) / time.Second),
		}
		if idx != nil && dir == s.gameDir() {
			if info, found := idx.GameInfo(session.GameID); found {
				if game.System != "ports" {
					game.Title, game.System = info.Title, info.System
				}
				if info.Art != "" {
					game.ArtworkID = info.ID
				}
			}
		}
		game.SystemLabel = game.System
		if game.System == "ports" {
			game.SystemLabel = "Game Ports"
		}
		for _, system := range gamelibrary.Systems {
			if system.ID == game.System {
				game.SystemLabel = system.Label
				break
			}
		}
		active = append(active, game)
	}
	return RespondSuccess(c, active)
}

func (s *Server) handleActiveGameArtwork(c *fiber.Ctx) error {
	cfg := s.configManager.GetConfig()
	idx, dir := s.games.Snapshot()
	if cfg == nil || idx == nil || dir != s.gameDir() {
		return c.SendStatus(fiber.StatusNotFound)
	}
	game, ok := idx.GameInfo(c.Params("id"))
	if !ok || game.Art == "" {
		return c.SendStatus(fiber.StatusNotFound)
	}

	now := time.Now()
	for _, player := range cfg.Players.Paired {
		session, active := s.gamePlayback.active(player.ID, now)
		if active && player.RevokedAt == "" && session.GameID == game.ID {
			return sendActiveGameArtwork(c, idx, dir, game.Art)
		}
	}
	return c.SendStatus(fiber.StatusNotFound)
}

func sendActiveGameArtwork(c *fiber.Ctx, idx *gamelibrary.Index, dir, id string) error {
	id, _, _ = strings.Cut(id, "-")
	local, file, err := idx.Open(id)
	var image io.ReadCloser = local
	if err != nil {
		image, file, err = idx.Cover(c.UserContext(), dir, id)
	}
	if err != nil {
		return c.SendStatus(fiber.StatusNotFound)
	}
	var contentType string
	switch strings.ToLower(filepath.Ext(file.Name)) {
	case ".png":
		contentType = "image/png"
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
	case ".webp":
		contentType = "image/webp"
	default:
		image.Close()
		return c.SendStatus(fiber.StatusNotFound)
	}
	c.Set("Content-Type", contentType)
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Cache-Control", "private, max-age=300")
	return c.SendStream(image, int(file.Size))
}
