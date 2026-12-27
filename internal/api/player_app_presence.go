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
	s.appPresence.update(player.ID, time.Now())
	s.gamePlayback.stopPlayer(player.ID, time.Now())
	return RespondSuccess(c, fiber.Map{"app": "Tater Tube Retro"})
}
