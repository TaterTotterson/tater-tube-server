package api

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/artwork"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/gameshare"
	"github.com/TaterTotterson/tater-tube-server/internal/tatermount"
	"github.com/gofiber/fiber/v2"
)

func (s *Server) gameDir() string {
	if s.config != nil && s.config.DataDir != "" {
		return filepath.Join(s.config.DataDir, "game-library")
	}
	return s.legacyGameDir()
}

func (s *Server) legacyGameDir() string {
	return filepath.Join(filepath.Dir(taterLocalLibraryDataDir(s.configManager.GetConfig())), "games")
}

func (s *Server) startGameLibrary(ctx context.Context) {
	dir, legacyDir := s.gameDir(), s.legacyGameDir()
	if err := gamelibrary.MigrateStorage(dir, legacyDir); err != nil {
		s.gameStorageErr = err
		slog.ErrorContext(ctx, "Could not migrate game library data", "from", legacyDir, "to", dir, "error", err)
		return
	}
	if err := gamelibrary.CleanPackingStaging(dir); err != nil {
		slog.WarnContext(ctx, "Could not clean TaterPak staging", "error", err)
	}
	playback := s.BackgroundPlayback()
	s.games.StartBackground(ctx, dir, playback)
	tatermount.Start(ctx, &s.games, dir)
	go func() {
		defer s.games.Paks.Close()
		s.games.RunSchedule(ctx, dir, playback)
	}()
}

func (s *Server) handleGameDashboard(c *fiber.Ctx) error {
	if s.gameStorageErr != nil {
		const message = "Could not migrate game library data. Check the server log."
		if c.Method() == "POST" {
			return RespondInternalError(c, message, s.gameStorageErr.Error())
		}
		dashboard := s.games.Dashboard()
		dashboard.Failure = message
		return RespondSuccess(c, dashboard)
	}
	if c.Method() == "POST" {
		if !gameOriginOK(c) {
			return RespondForbidden(c, "Open Game Library from the server dashboard", "")
		}
		var cfg gamelibrary.Settings
		if len(c.Body()) > 1<<20 || !c.Is("json") || c.BodyParser(&cfg) != nil {
			return RespondBadRequest(c, "Invalid game settings", "")
		}
		ctx := s.localLibraryScanCtx
		if ctx == nil {
			ctx = context.Background()
		}
		if !s.games.StartManual(ctx, s.gameDir(), &cfg) {
			return RespondError(c, 409, "BUSY", "A settings save or packing job is in progress", "")
		}
	}
	return s.gameStatus(c)
}

func gameOriginOK(c *fiber.Ctx) bool {
	if origin := c.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err == nil && strings.EqualFold(u.Host, string(c.Context().Host()))
	}
	return true
}

func (s *Server) gameStatus(c *fiber.Ctx) error {
	d := s.games.Dashboard()
	d.TaterMount = gameshare.MountEnabled()
	d.SwitchKeysReady = gamelibrary.SwitchKeysReady(s.gameDir())
	return RespondSuccess(c, d)
}

func (s *Server) handleSwitchKeysUpload(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	c.Set("Cache-Control", "no-store")
	if s.gameStorageErr != nil {
		return RespondServiceUnavailable(c, "Could not open the game library data directory", "")
	}
	data := c.BodyRaw()
	if !c.Is("application/octet-stream") {
		return RespondBadRequest(c, "Choose a prod.keys file", "")
	}
	if len(data) > gamelibrary.MaxSwitchKeysBytes {
		return RespondError(c, fiber.StatusRequestEntityTooLarge, "TOO_LARGE", "prod.keys must be at most 1 MiB", "")
	}
	err := s.games.SaveSwitchKeys(s.gameDir(), data)
	switch {
	case errors.Is(err, fs.ErrInvalid):
		return RespondBadRequest(c, "Choose a prod.keys text file containing key entries", "")
	case errors.Is(err, gamelibrary.ErrSwitchKeysBusy):
		return RespondError(c, fiber.StatusConflict, "BUSY", err.Error(), "")
	case err != nil:
		return RespondInternalError(c, "Could not save prod.keys in the server data directory", "")
	}
	return s.gameStatus(c)
}

func (s *Server) handleGamePacking(c *fiber.Ctx) error {
	if c.Method() == "GET" {
		idx, dir := s.games.Snapshot()
		if idx == nil || dir != s.gameDir() {
			return RespondBadRequest(c, "Scan the ROM library first", "")
		}
		return RespondSuccess(c, idx.ManagedItems(c.Query("system")))
	}
	if !gameOriginOK(c) {
		return RespondForbidden(c, "Open Game Library from the server dashboard", "")
	}
	var body struct {
		gamelibrary.ManagementRequest
		Confirmed bool `json:"confirmed"`
	}
	if s.gameStorageErr != nil || len(c.Body()) > 512 || !c.Is("json") || c.BodyParser(&body) != nil {
		return RespondBadRequest(c, "Invalid packing request", "")
	}
	switch body.Action {
	case "manage", "restore", "discard":
		if !body.Confirmed {
			return RespondBadRequest(c, "Confirm the library change first", "")
		}
		ctx := s.localLibraryScanCtx
		if ctx == nil {
			ctx = context.Background()
		}
		if err := s.games.Manage(ctx, s.gameDir(), body.ManagementRequest); err != nil {
			return RespondBadRequest(c, err.Error(), "")
		}
	case "cancel":
		s.games.StopPacking()
	default:
		return RespondBadRequest(c, "Unknown packing action", "")
	}
	return s.gameStatus(c)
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
		if c.QueryBool("xbox_browse", false) {
			system := strings.TrimSpace(c.Query("system"))
			games := make([]gamelibrary.Game, 0)
			for _, game := range idx.Catalog.Games {
				if system != "" && game.System != system {
					continue
				}
				if system == "switch" && !gamelibrary.SwitchBaseGame(game) {
					continue
				}
				row := gamelibrary.Game{ID: game.ID, System: game.System, Files: idx.XboxBrowseFiles(game)}
				if system != "" {
					row.Title, row.Genre, row.Art = game.Title, game.Genre, game.Art
				}
				if system == "switch" {
					row.Folder = game.Folder
					for _, file := range game.Files {
						if bundle, ok := idx.SwitchInstallBundle(file.ID); ok {
							row.SwitchInstall = &bundle
							break
						}
					}
				}
				games = append(games, row)
			}
			return RespondSuccess(c, fiber.Map{"games": games})
		}
		c.Set("ETag", `"`+idx.Revision+`"`)
		if c.Get("If-None-Match") == `"`+idx.Revision+`"` {
			return c.Status(304).Send(nil)
		}
		return RespondSuccess(c, idx.Catalog)
	})
	players.Get("/files/:id", func(c *fiber.Ctx) error {
		idx := c.Locals("gameIndex").(*gamelibrary.Index)
		id := c.Params("id")
		game, file, err := idx.StreamDownload(c.UserContext(), id, &s.games.Paks)
		var f io.ReadCloser = game
		if err != nil && idx.IsPacked(id) {
			slog.Warn("Could not restore archived game", "id", id, "error", err)
			return RespondServiceUnavailable(c, "Game could not be restored", "Check the TaterPak archive and server cache")
		}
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
		if idx.IsPacked(id) {
			c.Set("X-Tater-Output", "taterpak-stream")
			c.Response().ImmediateHeaderFlush = true
		}
		return c.SendStream(f, int(file.Size))
	})
	players.Get("/xbox/:id/manifest", s.handleXboxInstallManifest)
	players.Get("/xbox/:id/data", s.handleXboxInstallData)
	players.Get("/xbox/:id/stream", s.handleXboxInstallStream)
	players.Get("/xbox360/catalog", s.handleXbox360Catalog)
	players.Get("/xbox360/:id/manifest", s.handleXbox360Manifest)
	players.Get("/xbox360/:id/data", s.handleXbox360Data)
	players.Get("/xbox360/arcade/catalog", s.handleXbox360ArcadeCatalog)
	players.Get("/xbox360/arcade/:id/manifest", s.handleXbox360ArcadeManifest)
	players.Get("/xbox360/arcade/:id/data", s.handleXbox360ArcadeData)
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
