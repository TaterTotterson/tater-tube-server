package api

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/artwork"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
)

func (s *Server) gameDir() string {
	return filepath.Join(filepath.Dir(taterLocalLibraryDataDir(s.configManager.GetConfig())), "games")
}
func (s *Server) runGameLibrary(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		if s.BackgroundPlayback().Wait(ctx) != nil {
			return
		}
		s.games.StartAutomatic(ctx, s.gameDir(), s.BackgroundPlayback())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Server) handleGameDashboard(c *fiber.Ctx) error {
	if c.Method() == "POST" {
		var cfg gamelibrary.Settings
		if len(c.Body()) > 1<<20 || c.BodyParser(&cfg) != nil {
			return RespondBadRequest(c, "Invalid game settings", "")
		}
		if !s.games.Start(s.gameDir(), &cfg) {
			return RespondError(c, 409, "BUSY", "A scan is in progress", "")
		}
	}
	return RespondSuccess(c, s.games.Dashboard())
}

func (s *Server) setupGamePlayers(api fiber.Router) {
	players := api.Group("/v1/player/games", func(c *fiber.Ctx) error {
		cfg, token, ok := s.taterAuthorizedConfig(c)
		if !ok {
			return nil
		}
		player, ok := findTaterPlayerByToken(cfg, token)
		if !ok {
			return RespondUnauthorized(c, "Pair player", "")
		}
		idx, dir := s.games.Snapshot()
		if idx == nil || idx.Settings.Root == "" || idx.Scanned.IsZero() || dir != s.gameDir() {
			return RespondServiceUnavailable(c, "Game library is unavailable", "Check Game Library on the server")
		}
		c.Locals("gamesPlayer", player.ID)
		c.Locals("gameIndex", idx)
		c.Set("Cache-Control", "private, no-store")
		return c.Next()
	})
	players.Get("/catalog", func(c *fiber.Ctx) error {
		idx := c.Locals("gameIndex").(*gamelibrary.Index)
		c.Vary("X-Tater-Retro")
		tag, catalog := s.pixelGameCatalog(c, idx)
		c.Set("ETag", `"`+tag+`"`)
		if c.Get("If-None-Match") == `"`+tag+`"` {
			return c.Status(304).Send(nil)
		}
		return RespondSuccess(c, catalog)
	})
	players.Get("/files/:id", func(c *fiber.Ctx) error {
		idx := c.Locals("gameIndex").(*gamelibrary.Index)
		if id := c.Params("id"); c.Get("X-Tater-Retro") == "1" {
			if _, ok := idx.GameInfo(id); ok {
				if data, version := s.pixelBytes(c, id); data != nil {
					c.Set("X-Game-Version", version)
					c.Type("png")
					return c.Send(data)
				}
			}
		}
		local, file, err := idx.Open(c.Params("id"))
		var f io.ReadCloser = local
		if err != nil {
			f, file, err = idx.Cover(c.UserContext(), s.gameDir(), c.Params("id"))
			if artwork.WriteMessage(err) != "" {
				return RespondInternalError(c, "The game artwork folder is not writable", "")
			}
		}
		if err != nil {
			return c.SendStatus(404)
		}
		c.Set("Content-Type", "application/octet-stream")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Game-Version", file.Version)
		return c.SendStream(f, int(file.Size))
	})
	players.Post("/activity", func(c *fiber.Ctx) error {
		var events []gamelibrary.Event
		if len(c.Body()) > 512<<10 || c.BodyParser(&events) != nil {
			return RespondBadRequest(c, "Invalid activity", "")
		}
		a, err := s.games.Activity(events)
		if err != nil {
			return RespondBadRequest(c, "Could not update activity", "")
		}
		return RespondSuccess(c, a)
	})
	players.Get("/sync/:game/:slot", s.handleGameSync)
	players.Put("/sync/:game/:slot", s.handleGameSync)
}
func (s *Server) handleGameSync(c *fiber.Ctx) error {
	put := c.Method() == "PUT"
	data, revision, err := s.games.Blob(c.Locals("gamesPlayer").(string), c.Params("game"), c.Params("slot"), c.Get("X-Game-Revision"), c.Body(), put)
	if errors.Is(err, gamelibrary.ErrConflict) {
		return RespondError(c, 409, "CONFLICT", "Save changed on another player", "")
	}
	if err != nil {
		return RespondBadRequest(c, "Could not sync game data", "")
	}
	c.Set("X-Game-Revision", revision)
	c.Set("Content-Type", "application/octet-stream")
	if put || revision == "new" {
		return c.Status(204).Send(nil)
	}
	return c.Send(data)
}
