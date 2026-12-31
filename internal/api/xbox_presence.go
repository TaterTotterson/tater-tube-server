package api

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

const (
	xboxPresencePoll  = 5 * time.Second
	xboxPresenceStart = 45 * time.Second
)

type xboxPresenceRequest struct {
	State  string `json:"state"`
	GameID string `json:"game_id"`
	Title  string `json:"title"`
	System string `json:"system"`
	XBE    string `json:"xbe"`
	ROM    string `json:"rom"`
}

type xboxPresenceWatch struct {
	player, name, tokenHash string
	peer                    netip.Addr
	target                  string
	report                  gamePlaybackReport
	cancel                  context.CancelFunc
}

type xboxPresenceTracker struct {
	mu     sync.Mutex
	active map[string]*xboxPresenceWatch
	closed bool
}

func (t *xboxPresenceTracker) cancel(player string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.active[player]; w != nil {
		w.cancel()
	}
}

func (t *xboxPresenceTracker) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	for _, w := range t.active {
		w.cancel()
	}
}

func xboxPresencePath(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, ";", "\\"))
	if len(value) > 380 || strings.IndexFunc(value, unicode.IsControl) >= 0 ||
		!strings.HasPrefix(value, `\device\harddisk0\partition`) || !strings.HasSuffix(value, ".xbe") {
		return ""
	}
	return value
}

// The only network destination comes from the immediate authenticated Xbox
// connection. Never use Forwarded headers or an address supplied in JSON.
func xboxPresencePeer(c *fiber.Ctx) netip.Addr {
	peer, ok := netip.AddrFromSlice(c.Context().RemoteIP())
	if !ok || !peer.Unmap().Is4() || !peer.Unmap().IsPrivate() {
		return netip.Addr{}
	}
	return peer.Unmap()
}

func (s *Server) handleXboxPresence(c *fiber.Ctx) error {
	cfg, token, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	player, ok := findTaterPlayerByToken(cfg, token)
	if !ok {
		return RespondUnauthorized(c, "Pair player", "")
	}
	var req xboxPresenceRequest
	if len(c.Body()) > 4096 || c.BodyParser(&req) != nil {
		return RespondBadRequest(c, "Invalid Xbox presence request", "")
	}
	if req.State == "stop" {
		s.xboxPresence.cancel(player.ID)
		return c.SendStatus(fiber.StatusOK)
	}
	target, peer := xboxPresencePath(req.XBE), xboxPresencePeer(c)
	report := gamePlaybackReport{
		SessionID: uuid.NewString(), StartedAtMS: time.Now().UnixMilli(), State: "playing",
		GameID: strings.ToLower(req.GameID), Title: strings.TrimSpace(req.Title), System: req.System,
	}
	if report.GameID == "" {
		id := sha256.Sum256([]byte("xbox-local\x00" + player.ID + "\x00" + target + "\x00" + req.ROM))
		report.GameID = hex.EncodeToString(id[:])
	}
	if req.State != "launch" || target == "" || !peer.IsValid() ||
		(req.System != "xbox" && req.ROM == "") || len(req.ROM) > 400 || !report.valid() {
		return RespondBadRequest(c, "Invalid Xbox presence request", "")
	}

	ctx, cancel := context.WithCancel(context.Background())
	watch := &xboxPresenceWatch{
		player: player.ID, name: taterPlayerDisplayName(player), tokenHash: player.TokenHash,
		peer: peer, target: target, report: report, cancel: cancel,
	}
	t := &s.xboxPresence
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		cancel()
		return c.SendStatus(fiber.StatusServiceUnavailable)
	}
	if t.active == nil {
		t.active = make(map[string]*xboxPresenceWatch)
	}
	if old := t.active[player.ID]; old != nil {
		old.cancel()
		now := time.Now()
		if previous, active := s.gamePlayback.active(old.player, now); active && previous.SessionID == old.report.SessionID {
			s.stopXboxPresenceSession(old, previous.playStarted, previous.lastSeen, now)
		}
	}
	t.active[player.ID] = watch
	t.mu.Unlock()
	go s.watchXboxPresence(ctx, watch)
	return c.SendStatus(fiber.StatusOK)
}

func readXboxPresence(ctx context.Context, peer netip.Addr) (string, error) {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(peer.String(), "731"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return queryXboxPresence(conn)
}

func queryXboxPresence(conn net.Conn) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return "", err
	}
	reader := bufio.NewReaderSize(conn, 512)
	greeting, err := reader.ReadSlice('\n')
	if err != nil || !strings.HasPrefix(string(greeting), "201- ") {
		return "", errors.New("Xbox Debug Monitor did not respond")
	}
	if _, err := io.WriteString(conn, "taterpresence!state\r\n"); err != nil {
		return "", err
	}
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	reply, ok := strings.CutPrefix(strings.TrimRight(string(line), "\r\n"), "200- tater-presence-v1 ")
	if !ok {
		return "", errors.New("Xbox presence extension is unavailable")
	}
	running := xboxPresencePath(reply)
	if running == "" {
		return "", errors.New("Xbox has not reported a running title")
	}
	return running, nil
}

func (s *Server) watchXboxPresence(ctx context.Context, w *xboxPresenceWatch) {
	defer w.cancel()
	var started, lastSeen time.Time
	defer func() { s.finishXboxPresence(w, started, lastSeen) }()
	tick := time.NewTicker(xboxPresencePoll)
	defer tick.Stop()
	deadline := time.Now().Add(xboxPresenceStart)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !s.xboxPresencePaired(w) {
			return
		}
		running, err := readXboxPresence(ctx, w.peer)
		now := time.Now()
		switch {
		case err == nil && running == w.target && ctx.Err() == nil:
			if started.IsZero() {
				started = now
			}
			if !s.refreshXboxPresence(w, started, now) {
				return
			}
			lastSeen = now
		case lastSeen.IsZero() && !now.Before(deadline):
			return
		case !lastSeen.IsZero() && (err == nil || now.Sub(lastSeen) >= gamePlaybackTimeout):
			return
		}
	}
}

func (s *Server) xboxPresencePaired(w *xboxPresenceWatch) bool {
	cfg := s.configManager.GetConfig()
	if cfg != nil {
		for _, player := range cfg.Players.Paired {
			if player.ID == w.player && player.RevokedAt == "" && player.TokenHash == w.tokenHash {
				return true
			}
		}
	}
	return false
}

func (s *Server) refreshXboxPresence(w *xboxPresenceWatch, started, now time.Time) bool {
	t := &s.xboxPresence
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.active[w.player] != w {
		return false
	}
	report := w.report
	report.ElapsedSeconds = int64(min(now.Sub(started), maxGamePlaybackTime) / time.Second)
	previous, active := s.gamePlayback.active(w.player, now)
	if !s.gamePlayback.update(w.player, report, now) {
		return false
	}
	if started.Equal(now) && s.streamTracker != nil {
		s.streamTracker.SetPlayerPlaybackPresence(nzbfilesystem.ActiveStream{PlayerID: w.player}, false)
	}
	if active && previous.SessionID != report.SessionID {
		previous.State = "stopped"
		previous.ElapsedSeconds = int64(min(now.Sub(previous.playStarted), maxGamePlaybackTime) / time.Second)
		s.recordGameActivity(w.player, w.name, previous.gamePlaybackReport, previous.playStarted, now)
	}
	s.recordGameActivity(w.player, w.name, report, started, now)
	return true
}

func (s *Server) finishXboxPresence(w *xboxPresenceWatch, started, lastSeen time.Time) {
	t := &s.xboxPresence
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active[w.player] != w {
		return
	}
	delete(t.active, w.player)
	if !lastSeen.IsZero() {
		s.stopXboxPresenceSession(w, started, lastSeen, time.Now())
	}
}

func (s *Server) stopXboxPresenceSession(w *xboxPresenceWatch, started, lastSeen, now time.Time) {
	report := w.report
	report.State = "stopped"
	report.ElapsedSeconds = int64(min(lastSeen.Sub(started), maxGamePlaybackTime) / time.Second)
	if s.gamePlayback.update(w.player, report, now) {
		s.recordGameActivity(w.player, w.name, report, started, lastSeen)
	}
}
