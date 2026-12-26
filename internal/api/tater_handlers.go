package api

import (
	"github.com/TaterTotterson/tater-tube-server/internal/version"
	"github.com/gofiber/fiber/v2"
)

func (s *Server) handleTaterServerInfo(c *fiber.Ctx) error {
	providerCount := 0
	activeStreamCount := 0
	if s.configManager != nil {
		if cfg := s.configManager.GetConfig(); cfg != nil {
			providerCount = len(cfg.Providers)
		}
	}
	if s.streamTracker != nil {
		activeStreamCount = len(s.streamTracker.GetActive())
	}

	return RespondSuccess(c, map[string]any{
		"name":           "Tater Tube Server",
		"version":        version.Version,
		"git_commit":     version.GitCommit,
		"ready":          s.IsReady(),
		"started_at":     s.startTime,
		"providers":      providerCount,
		"active_streams": activeStreamCount,
		"modules":        []string{"usenet_streaming"},
		"stream_path":    "/api/files/stream",
		"endpoints": map[string]string{
			"player_home":          "/api/v1/player/home",
			"player_local_artwork": "/api/v1/player/artwork/local",
			"server":               "/api/tater/server",
			"players":              "/api/tater/players",
			"game_catalog":         "/api/v1/player/games/catalog",
			"player_pair":          "/api/tater/players/pair",
			"player_pairing_codes": "/api/tater/players/codes",
			"usenet_status":        "/api/tater/usenet/status",
			"usenet_catalog":       "/api/tater/usenet/catalog",
			"bumper_settings":      "/api/tater/bumpers/settings",
			"bumper_next":          "/api/tater/bumpers/next",
			"bumper_file":          "/api/tater/bumpers/file/{name}",
			"usenet_items":         "/api/tater/usenet/items",
			"usenet_search":        "/api/tater/usenet/search",
			"usenet_discover":      "/api/tater/usenet/discover",
			"usenet_trending":      "/api/tater/usenet/trending",
			"usenet_play":          "/api/tater/usenet/play",
			"active_streams":       "/api/tater/streams/active",
			"active_streams_stop":  "/api/tater/streams/active/stop",
			"continue_watching":    "/api/tater/playstate/continue",
			"play_state":           "/api/tater/playstate",
			"next_local_episode":   "/api/tater/playstate/next",
			"music_libraries":      "/api/tater/music/libraries",
			"music_albums":         "/api/tater/music/albums",
			"music_tracks":         "/api/tater/music/tracks",
			"music_catalog":        "/api/tater/music/catalog",
			"local_stream":         "/api/tater/local/stream",
			"tv_lineup":            "/api/tater/tv/lineup",
			"ota_lineup":           OverTheAirLineupPath,
			"ota_stream":           OverTheAirStreamPath,
			"tv_commercial_file":   "/api/tater/tv/commercials/file",
		},
	})
}
