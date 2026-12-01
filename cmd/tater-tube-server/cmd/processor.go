package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/api"
	"github.com/TaterTotterson/tater-tube-server/internal/arrs"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/slogutil"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "processor",
		Short: "Run a standalone local-library processing node",
		Args:  cobra.NoArgs,
		RunE:  runProcessor,
	})
}

func runProcessor(cmd *cobra.Command, args []string) error {
	path := configFile
	if !cmd.Flags().Changed("config") {
		path = filepath.Join("processor", "config.yaml")
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		cfg := config.DefaultConfig(filepath.Dir(path))
		cfg.Server.Port = 8090
		enabled, disabled := true, false
		cfg.LocalMedia.Enabled = &enabled
		cfg.LocalMedia.TMDBEnabled = &disabled
		cfg.LocalMedia.AudioDBEnabled = &disabled
		if err := config.SaveToFile(cfg, path); err != nil {
			return err
		}
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		return err
	}
	if err := cfg.ValidateDirectories(); err != nil {
		return err
	}
	logger, level := slogutil.SetupLogRotationWithFallback(cfg.Log, cfg.Log.Level)
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	manager := config.NewManager(cfg, path)
	db, err := initializeDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	db.StartCheckpointLoop(ctx, 5*time.Minute)
	repos := setupRepositories(ctx, db)
	auth, err := setupAuthService(ctx, cfg, repos.UserRepo, cfg.Auth.LoginRequired != nil && *cfg.Auth.LoginRequired)
	if err != nil {
		return err
	}
	arrsService := arrs.NewService(manager.GetConfigGetter(), manager, repos.UserRepo, repos.MainRepo)
	server := api.NewServer(&api.Config{Prefix: "/api", Processor: true},
		repos.MainRepo, repos.HealthRepo, auth, repos.UserRepo, manager, nil, nil, nil, nil, nil, arrsService, nil, nil, nil)
	app, debug := createFiberApp(ctx, cfg)
	api.RegisterLogLevelHandler(ctx, manager, debug, level)
	server.SetLogFilePath(slogutil.GetLogFilePath(cfg.Log))
	server.SetupRoutes(app)
	app.Get("/live", handleFiberHealth)
	setupSPARoutes(app)
	server.SetReady(true)

	port := fmt.Sprintf(":%d", cfg.Server.Port)
	httpServer := &http.Server{
		Addr: port, Handler: adaptor.FiberApp(app), ReadHeaderTimeout: 10 * time.Second,
	}
	serveError := make(chan error, 1)
	go func() { serveError <- httpServer.ListenAndServe() }()
	logger.Info("Tater Tube Processor started", "port", cfg.Server.Port)
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
		_ = httpServer.Shutdown(shutdown)
	}()
	select {
	case err := <-serveError:
		return err
	case <-ctx.Done():
		return nil
	}
}
