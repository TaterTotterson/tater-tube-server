package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestPairedPlayerAppPresenceExpires(t *testing.T) {
	manager := &mockConfigManager{cfg: &config.Config{}}
	manager.cfg.Players.Paired = []config.PlayerConfig{{ID: "console", Name: "Xbox 360",
		TokenHash: hashTaterSecret("paired-token")}}
	server := &Server{configManager: manager, streamTracker: NewStreamTracker(nil)}
	defer server.streamTracker.Stop()
	report := gamePlaybackReport{SessionID: "game", StartedAtMS: 1,
		State: "playing", GameID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Title: "Sample", System: "xbox360"}
	server.gamePlayback.update("console", report, time.Now())
	server.recordGameActivity("console", "Xbox 360", report, time.Now(), time.Now())
	app := fiber.New()
	app.Post("/presence", server.handlePlayerAppPresence)
	app.Get("/players", server.handleTaterPlayers)
	request := httptest.NewRequest(http.MethodPost, "/presence", bytes.NewReader([]byte("{}")))
	request.Header.Set("Authorization", "Bearer paired-token")
	response, err := app.Test(request)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	response.Body.Close()
	get := func() taterPlayersResponse {
		t.Helper()
		response, err := app.Test(httptest.NewRequest(http.MethodGet, "/players", nil))
		require.NoError(t, err)
		defer response.Body.Close()
		var body testAPIResponse[taterPlayersResponse]
		require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
		return body.Data
	}
	require.Equal(t, "Tater Tube Retro", get().Players[0].App)
	_, playing := server.gamePlayback.active("console", time.Now())
	require.False(t, playing, "Retro reopening must clear the previous game")
	activity := server.streamTracker.GetHistory()
	require.Len(t, activity, 1)
	require.Equal(t, "Completed", activity[0].Status)
	server.appPresence.update("console", time.Now().Add(-playerAppPresenceTimeout))
	require.Empty(t, get().Players[0].App)
}

type testAPIResponse[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

func TestTaterPairPlayerUsesPairingCodeName(t *testing.T) {
	app := fiber.New()
	manager := &mockConfigManager{cfg: &config.Config{}}
	server := &Server{configManager: manager}
	app.Post("/codes", server.handleTaterCreatePairingCode)
	app.Post("/pair", server.handleTaterPairPlayer)

	codeBody, err := json.Marshal(map[string]string{"name": "Living Room"})
	require.NoError(t, err)
	codeReq := httptest.NewRequest(http.MethodPost, "/codes", bytes.NewReader(codeBody))
	codeReq.Header.Set("Content-Type", "application/json")
	codeResp, err := app.Test(codeReq)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, codeResp.StatusCode)

	var codeEnvelope testAPIResponse[taterPairingCodeResponse]
	require.NoError(t, json.NewDecoder(codeResp.Body).Decode(&codeEnvelope))
	require.True(t, codeEnvelope.Success)
	require.NotEmpty(t, codeEnvelope.Data.Code)
	require.Equal(t, "Living Room", codeEnvelope.Data.Name)

	pairBody, err := json.Marshal(map[string]string{
		"pin":  codeEnvelope.Data.Code,
		"name": "Tater Tube Player",
	})
	require.NoError(t, err)
	pairReq := httptest.NewRequest(http.MethodPost, "/pair", bytes.NewReader(pairBody))
	pairReq.Header.Set("Content-Type", "application/json")
	pairResp, err := app.Test(pairReq)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, pairResp.StatusCode)

	require.Len(t, manager.cfg.Players.Paired, 1)
	require.Equal(t, "Living Room", manager.cfg.Players.Paired[0].Name)
	require.Empty(t, manager.cfg.Players.PairingCodes)
}

func TestTaterUpdatePlayerRenamesPairedPlayer(t *testing.T) {
	app := fiber.New()
	manager := &mockConfigManager{cfg: &config.Config{
		Players: config.PlayersConfig{
			Paired: []config.PlayerConfig{
				{
					ID:         "player-1",
					Name:       "Old Name",
					TokenHash:  "hash",
					CreatedAt:  time.Now().UTC().Format(time.RFC3339),
					LastSeenAt: time.Now().UTC().Format(time.RFC3339),
				},
			},
		},
	}}
	server := &Server{configManager: manager}
	app.Patch("/players/:id", server.handleTaterUpdatePlayer)

	body, err := json.Marshal(map[string]string{"name": "Bedroom CRT"})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPatch, "/players/player-1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var envelope testAPIResponse[taterPlayerResponse]
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&envelope))
	require.True(t, envelope.Success)
	require.Equal(t, "Bedroom CRT", envelope.Data.Name)
	require.Equal(t, "Bedroom CRT", manager.cfg.Players.Paired[0].Name)
}

func TestTaterUpdatePlayerLinksCompatibleDisplayAndMovesExistingLink(t *testing.T) {
	app := fiber.New()
	manager := &mockConfigManager{cfg: &config.Config{
		Players: config.PlayersConfig{Paired: []config.PlayerConfig{
			{ID: "player-1", Name: "Living Room", LinkedDisplayID: "rook-1"},
			{ID: "player-2", Name: "Bedroom"},
		}},
	}}
	server := &Server{configManager: manager, taterDisplayWake: make(chan taterDisplayWork, 8)}
	server.taterDisplaySatellites.Store("rook-1", taterDisplaySatellite{
		ID: "rook-1", Name: "Kitchen Rook",
		Online: true, Compatible: true, LastSeenAt: time.Now().UTC(),
	})
	app.Patch("/players/:id", server.handleTaterUpdatePlayer)

	body, err := json.Marshal(map[string]string{
		"linked_display_id": "rook-1",
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPatch, "/players/player-2", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Empty(t, manager.cfg.Players.Paired[0].LinkedDisplayID)
	require.Equal(t, "rook-1", manager.cfg.Players.Paired[1].LinkedDisplayID)
}

func TestTaterActiveStreamsUsesPlayerIDWhenNamesMatch(t *testing.T) {
	app := fiber.New()
	manager := &mockConfigManager{cfg: &config.Config{
		Players: config.PlayersConfig{Paired: []config.PlayerConfig{
			{ID: "player-1", Name: "Tater Tube Player", TokenHash: hashTaterSecret("player-token")},
			{ID: "player-2", Name: "Tater Tube Player", TokenHash: hashTaterSecret("other-token")},
		}},
	}}
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	owned := tracker.AddStream("/movies/owned.mkv", "Local", "Tater Tube Player", "127.0.0.1", "TestAgent", 1000)
	tracker.SetPlayerID(owned.ID, "player-1")
	other := tracker.AddStream("/movies/other.mkv", "Local", "Tater Tube Player", "127.0.0.1", "TestAgent", 1000)
	tracker.SetPlayerID(other.ID, "player-2")

	server := &Server{configManager: manager, streamTracker: tracker}
	app.Get("/streams", server.handleTaterActiveStreams)
	req := httptest.NewRequest(http.MethodGet, "/streams", nil)
	req.Header.Set("Authorization", "Bearer player-token")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var envelope testAPIResponse[[]nzbfilesystem.ActiveStream]
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&envelope))
	require.True(t, envelope.Success)
	require.Len(t, envelope.Data, 1)
	require.Equal(t, "player-1", envelope.Data[0].PlayerID)
	require.Equal(t, "/movies/owned.mkv", envelope.Data[0].FilePath)
}

func TestTaterServerInfoIncludesActiveStreamCount(t *testing.T) {
	app := fiber.New()
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	tracker.AddStream("/movies/playing.mkv", "Local", "Living Room", "127.0.0.1", "TestAgent", 1000)

	server := &Server{streamTracker: tracker, startTime: time.Now()}
	server.SetReady(true)
	app.Get("/server", server.handleTaterServerInfo)

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/server", nil))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var envelope testAPIResponse[struct {
		ActiveStreams int  `json:"active_streams"`
		Ready         bool `json:"ready"`
	}]
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&envelope))
	require.True(t, envelope.Success)
	require.True(t, envelope.Data.Ready)
	require.Equal(t, 1, envelope.Data.ActiveStreams)
}
