package api

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestXboxPresenceTitleLookup(t *testing.T) {
	cases := []struct {
		reply, running string
	}{
		{"200- tater-presence-v1 \\Device\\Harddisk0\\Partition1\\Games\\Test Game;default.xbe\r\n",
			`\device\harddisk0\partition1\games\test game\default.xbe`},
		{"407- unknown command\r\n", ""},
		{"200- tater-presence-v1 \r\n", ""},
		{"200- tater-presence-v1 " + strings.Repeat("a", 512) + "\r\n", ""},
	}
	for _, tc := range cases {
		client, console := net.Pipe()
		seen := make(chan string, 1)
		go func() {
			defer console.Close()
			_ = console.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = io.WriteString(console, "201- connected\r\n")
			line, _ := bufio.NewReader(console).ReadString('\n')
			seen <- line
			_, _ = io.WriteString(console, tc.reply)
		}()
		running, err := queryXboxPresence(client)
		client.Close()
		require.Equal(t, "taterpresence!state\r\n", <-seen)
		require.Equal(t, tc.running, running)
		if tc.running == "" {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
	}
}

func TestXboxPresenceTracksAndClearsConfirmedSession(t *testing.T) {
	s := &Server{}
	now := time.Now()
	w := &xboxPresenceWatch{player: "xbox", report: gamePlaybackReport{
		SessionID: "first", StartedAtMS: now.UnixMilli(), State: "playing",
		Title: "Game Center ROM", System: "snes", GameID: strings.Repeat("a", 64),
	}}
	s.xboxPresence.active = map[string]*xboxPresenceWatch{w.player: w}
	_, live := s.gamePlayback.active(w.player, now)
	require.False(t, live, "a launch request alone has no live game")
	require.True(t, s.refreshXboxPresence(w, now, now))
	progress := now.Add(5 * time.Second)
	require.True(t, s.refreshXboxPresence(w, now, progress))
	current, live := s.gamePlayback.active(w.player, progress)
	require.True(t, live)
	require.Equal(t, "Game Center ROM", current.Title)
	require.EqualValues(t, 5, current.ElapsedSeconds)
	_, live = s.gamePlayback.active(w.player, progress.Add(gamePlaybackTimeout))
	require.False(t, live)
	s.finishXboxPresence(w, now, progress)
	_, live = s.gamePlayback.active(w.player, progress)
	require.False(t, live, "a confirmed exit clears the live game")
	require.False(t, s.refreshXboxPresence(w, now, progress.Add(time.Second)), "an ended watch cannot revive it")
}

func TestXboxPresenceDoesNotDialForwardedAddress(t *testing.T) {
	const token = "paired-console"
	cfg := &config.Config{}
	cfg.Players.Paired = []config.PlayerConfig{{ID: "xbox", TokenHash: hashTaterSecret(token)}}
	s := &Server{configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New(fiber.Config{ProxyHeader: "X-Forwarded-For"})
	app.Post("/presence", s.handleXboxPresence)
	req := httptest.NewRequest(http.MethodPost, "/presence", strings.NewReader(`{
		"state":"launch","title":"A game","system":"xbox","xbe":"\\Device\\Harddisk0\\Partition1\\Games\\Test\\default.xbe"
	}`))
	req.Header.Set("X-Forwarded-For", "192.168.1.55")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	require.Empty(t, s.xboxPresence.active)
}
