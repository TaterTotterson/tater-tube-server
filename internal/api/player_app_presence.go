package api

import (
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

const playerAppPresenceTimeout = 90 * time.Second

type playerAppPresence struct {
	mu       sync.Mutex
	lastSeen map[string]time.Time
}

func (p *playerAppPresence) update(id string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastSeen == nil {
		p.lastSeen = make(map[string]time.Time)
	}
	p.lastSeen[id] = now
}

func (p *playerAppPresence) active(id string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	last, ok := p.lastSeen[id]
	return ok && now.Sub(last) < playerAppPresenceTimeout
}

func (s *Server) handlePlayerAppPresence(c *fiber.Ctx) error {
	cfg, token, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	player, ok := findTaterPlayerByToken(cfg, token)
	if !ok {
		return RespondUnauthorized(c, "Invalid player token", "")
	}
	now := time.Now()
	if session, active := s.gamePlayback.active(player.ID, now); active {
		elapsed := int64(min(now.Sub(session.playStarted), maxGamePlaybackTime) / time.Second)
		if err := s.games.RecordPlayback(session.GameID, playbackSessionKey(player.ID, session.gamePlaybackReport), elapsed); err != nil {
			return RespondInternalError(c, "Failed to save game play history", err.Error())
		}
		session.State = "stopped"
		session.ElapsedSeconds = elapsed
		s.recordGameActivity(player.ID, taterPlayerDisplayName(player), session.gamePlaybackReport, session.playStarted, now)
	}
	s.appPresence.update(player.ID, now)
	s.gamePlayback.stopPlayer(player.ID, now)
	return RespondSuccess(c, fiber.Map{"app": "Tater Tube Retro"})
}
