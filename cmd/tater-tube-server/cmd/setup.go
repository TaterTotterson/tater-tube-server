package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/api"
	"github.com/TaterTotterson/tater-tube-server/internal/arrs"
	"github.com/TaterTotterson/tater-tube-server/internal/auth"
	"github.com/TaterTotterson/tater-tube-server/internal/background"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/health"
	"github.com/TaterTotterson/tater-tube-server/internal/importer"
	"github.com/TaterTotterson/tater-tube-server/internal/metadata"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem/segcache"
	"github.com/TaterTotterson/tater-tube-server/internal/pool"
	"github.com/TaterTotterson/tater-tube-server/internal/progress"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	fLogger "github.com/gofiber/fiber/v2/middleware/logger"
)

// repositorySet holds all database repositories
type repositorySet struct {
	MainRepo   *database.Repository
	HealthRepo *database.HealthRepository
	UserRepo   *database.UserRepository
}

// initializeDatabase creates and initializes the database
func initializeDatabase(ctx context.Context, cfg *config.Config) (*database.DB, error) {
	dbConfig := database.Config{
		Type:         cfg.Database.Type,
		DatabasePath: cfg.Database.Path,
		DSN:          cfg.Database.DSN,
	}

	db, err := database.NewDB(dbConfig)
	if err != nil {
		slog.ErrorContext(ctx, "failed to initialize database", "err", err)
		return nil, err
	}

	return db, nil
}

// initializeMetadata creates metadata service and reader
func initializeMetadata(cfg *config.Config) (*metadata.MetadataService, *metadata.MetadataReader) {
	metadataService := metadata.NewMetadataService(cfg.Metadata.RootPath)
	metadataReader := metadata.NewMetadataReader(metadataService)
	return metadataService, metadataReader
}

// initializeImporter creates and starts the importer service
func initializeImporter(
	ctx context.Context,
	cfg *config.Config,
	metadataService *metadata.MetadataService,
	db *database.DB,
	poolManager pool.Manager,
	configGetter config.ConfigGetter,
	broadcaster *progress.ProgressBroadcaster,
	userRepo *database.UserRepository,
	healthRepo *database.HealthRepository,
) (*importer.Service, error) {
	// Set defaults for workers if not configured
	maxProcessorWorkers := cfg.Import.MaxProcessorWorkers
	if maxProcessorWorkers <= 0 {
		maxProcessorWorkers = 2 // Default: 2 parallel workers
	}

	serviceConfig := importer.ServiceConfig{
		Workers: maxProcessorWorkers,
	}

	importerService, err := importer.NewService(serviceConfig, metadataService, db, poolManager, configGetter, healthRepo, broadcaster, userRepo)
	if err != nil {
		slog.ErrorContext(ctx, "failed to create importer service", "err", err)
		return nil, err
	}

	// Start importer service
	if err := importerService.Start(ctx); err != nil {
		slog.ErrorContext(ctx, "failed to start importer service", "err", err)
		return nil, err
	}

	return importerService, nil
}

// initializeFilesystem creates the NZB filesystem with health tracking
func initializeFilesystem(
	ctx context.Context,
	metadataService *metadata.MetadataService,
	healthRepo *database.HealthRepository,
	arrsService *arrs.Service,
	poolManager pool.Manager,
	configGetter config.ConfigGetter,
	streamTracker nzbfilesystem.StreamTracker,
	cacheSource *segcache.Source,
) *nzbfilesystem.NzbFilesystem {
	// Reset all in-progress file health checks on start up
	if err := healthRepo.ResetFileAllChecking(ctx); err != nil {
		slog.ErrorContext(ctx, "failed to reset in progress file health", "err", err)
	}

	// Create metadata-based remote file handler
	metadataRemoteFile := nzbfilesystem.NewMetadataRemoteFile(
		metadataService,
		healthRepo,
		arrsService,
		poolManager,
		configGetter,
		streamTracker,
		cacheSource,
	)

	// Create filesystem backed by metadata
	return nzbfilesystem.NewNzbFilesystem(metadataRemoteFile)
}

// setupNNTPPool initializes the NNTP connection pool
func setupNNTPPool(ctx context.Context, cfg *config.Config, poolManager pool.Manager) error {
	if len(cfg.Providers) > 0 {
		providers := cfg.ToNNTPProviders()
		if err := poolManager.SetProviders(providers); err != nil {
			slog.ErrorContext(ctx, "failed to create initial NNTP pool", "err", err)
			return err
		}
		slog.InfoContext(ctx, "NNTP connection pool initialized", "provider_count", len(cfg.Providers))
	} else {
		slog.InfoContext(ctx, "Starting server without NNTP providers - configure via API to enable downloads")
	}

	return nil
}

// createFiberApp creates and configures the Fiber application
func createFiberApp(ctx context.Context, cfg *config.Config) (*fiber.App, *bool) {
	app := fiber.New(fiber.Config{
		RequestMethods: fiber.DefaultMethods,
		BodyLimit:      100 * 1024 * 1024, // 100MB limit for uploads (e.g. nzbdav DBs)
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			if e, ok := err.(*fiber.Error); ok {
				code = e.Code
			}
			slog.ErrorContext(ctx, "Fiber error", "path", c.Path(), "method", c.Method(), "error", err)
			return c.Status(code).JSON(fiber.Map{
				"error": err.Error(),
			})
		},
	})

	// Conditional Fiber request logging - only in debug mode
	debugMode := cfg.Log.Level == "debug"

	// Create the logger middleware but wrap it to check debug mode
	fiberLogger := fLogger.New()
	app.Use(func(c *fiber.Ctx) error {
		if debugMode {
			return fiberLogger(c)
		}
		return c.Next()
	})

	return app, &debugMode
}

// setupRepositories creates all database repositories
func setupRepositories(ctx context.Context, db *database.DB) *repositorySet {
	dbConn := db.Connection()
	d := db.Dialect()

	return &repositorySet{
		MainRepo:   database.NewRepository(dbConn, d),
		HealthRepo: database.NewHealthRepository(dbConn, d),
		UserRepo:   database.NewUserRepository(dbConn, d),
	}
}

// setupAuthService creates and initializes the authentication service.
func setupAuthService(ctx context.Context, cfg *config.Config, userRepo *database.UserRepository, loginRequired bool) (*auth.Service, error) {
	slog.InfoContext(ctx, "Password authentication initialized", "login_required", loginRequired)
	return nil, nil
}

// setupStreamHandler creates the HTTP stream handler for file streaming
func setupStreamHandler(
	nzbFilesystem *nzbfilesystem.NzbFilesystem,
	userRepo *database.UserRepository,
	streamTracker *api.StreamTracker,
	configGetter config.ConfigGetter,
) *api.StreamHandler {
	return api.NewStreamHandler(nzbFilesystem, userRepo, streamTracker, configGetter)
}

// setupAPIServer creates and configures the API server
func setupAPIServer(
	app *fiber.App,
	repos *repositorySet,
	authService *auth.Service,
	configManager *config.Manager,
	metadataReader *metadata.MetadataReader,
	metadataService *metadata.MetadataService,
	nzbFilesystem *nzbfilesystem.NzbFilesystem,
	poolManager pool.Manager,
	importerService *importer.Service,
	arrsService *arrs.Service,
	progressBroadcaster *progress.ProgressBroadcaster,
	streamTracker *api.StreamTracker,
	cacheSource *segcache.Source,
) *api.Server {
	apiConfig := &api.Config{
		Prefix:  "/api",
		DataDir: filepath.Dir(configFile),
	}

	apiServer := api.NewServer(
		apiConfig,
		repos.MainRepo,
		repos.HealthRepo,
		authService,
		repos.UserRepo,
		configManager,
		metadataReader,
		metadataService,
		nzbFilesystem,
		poolManager,
		importerService,
		arrsService,
		progressBroadcaster,
		streamTracker,
		cacheSource,
	)

	apiServer.SetupRoutes(app)
	if !loopbackOnly() {
		if err := apiServer.StartTaterDisplayDiscovery(); err != nil {
			slog.Warn("Companion Display discovery is unavailable", "error", err)
		}
	}

	// Add simple liveness endpoint for Docker health checks
	app.Get("/live", handleFiberHealth)

	return apiServer
}

// initializeSegmentCache creates and starts the segment cache manager, loading it into
// source. Returns the manager so the caller can defer Stop(). Returns nil if CachePath
// is not configured (enabled/disabled is checked at read-time via source.Store()).
func initializeSegmentCache(ctx context.Context, cfg *config.Config, source *segcache.Source) *segcache.Manager {
	if cfg.SegmentCache.CachePath == "" {
		slog.InfoContext(ctx, "Segment cache not configured (no cache_path set)")
		return nil
	}

	mgrCfg := segcache.ManagerConfig{
		CachePath:      cfg.SegmentCache.CachePath,
		MaxSizeBytes:   int64(cfg.SegmentCache.MaxSizeGB) * 1024 * 1024 * 1024,
		ExpiryDuration: time.Duration(cfg.SegmentCache.ExpiryHours) * time.Hour,
	}.WithDefaults()

	mgr, err := segcache.NewManager(mgrCfg, slog.Default().With("component", "segcache"))
	if err != nil {
		slog.WarnContext(ctx, "Failed to create segment cache manager, running without segment cache", "error", err)
		return nil
	}

	mgr.Start(ctx)
	source.Swap(mgr)
	slog.InfoContext(ctx, "Segment cache started (catalog loads in background)",
		"cache_path", mgrCfg.CachePath,
		"max_size_bytes", mgrCfg.MaxSizeBytes,
		"expiry_duration", mgrCfg.ExpiryDuration)

	return mgr
}

// startHealthWorker creates and starts the health monitoring worker
func startHealthWorker(
	ctx context.Context,
	cfg *config.Config,
	healthRepo *database.HealthRepository,
	poolManager pool.Manager,
	configManager *config.Manager,
	arrsService *arrs.Service,
	importerService importer.ImportService,
	broadcaster *progress.ProgressBroadcaster,
	playback background.Playback,
) (*health.HealthWorker, *health.LibrarySyncWorker, error) {
	// Create metadata service for health worker
	metadataService := metadata.NewMetadataService(cfg.Metadata.RootPath)

	// Create health checker
	healthChecker := health.NewHealthChecker(
		healthRepo,
		metadataService,
		poolManager,
		configManager.GetConfigGetter(),
	)

	healthWorker := health.NewHealthWorker(
		healthChecker,
		healthRepo,
		metadataService,
		arrsService,
		importerService,
		configManager.GetConfigGetter(),
		broadcaster,
	)

	// Create library sync worker (always create, but only start if enabled)
	librarySyncWorker := health.NewLibrarySyncWorker(
		metadataService,
		healthRepo,
		configManager.GetConfigGetter(),
		configManager,
	)

	healthWorker.Playback = playback
	librarySyncWorker.Playback = playback

	// Only start health system if enabled
	if cfg.Health.Enabled != nil && *cfg.Health.Enabled {
		// Start health worker with the main context
		if err := healthWorker.Start(ctx); err != nil {
			slog.ErrorContext(ctx, "Failed to start health worker", "error", err)
			return nil, nil, err
		}

		// Start library sync worker
		librarySyncWorker.StartLibrarySync(ctx)

		slog.InfoContext(ctx, "Health system started")
	} else {
		slog.InfoContext(ctx, "Health system disabled - no health monitoring or repairs will occur")
	}

	return healthWorker, librarySyncWorker, nil
}

// createHTTPServer creates the HTTP server with routing
func createHTTPServer(apiServer *api.Server, app *fiber.App, streamHandler *api.StreamHandler, streamTracker *api.StreamTracker, port int, configGetter config.ConfigGetter) *http.Server {
	// Mount stream handler directly (no Fiber adapter needed)
	streamHTTPHandler := streamHandler.GetHTTPHandler()

	// Convert Fiber app to HTTP handler for all other routes
	fiberHTTPHandler := adaptor.FiberApp(app)
	localStreamHTTPHandler := api.NewLocalStreamHandler(
		configGetter, streamTracker, apiServer.AuthorizeTaterCorePlaybackStream,
	).GetHTTPHandler()
	overTheAirHTTPHandler := api.NewOverTheAirHandler(configGetter, streamTracker)
	taterTVStreamHTTPHandler := api.NewTaterTVStreamHandler(configGetter, streamTracker).GetHTTPHandler()
	taterBumperStreamHTTPHandler := api.NewTaterBumperStreamHandler(configGetter, streamTracker).GetHTTPHandler()
	foil := apiServer.TaterFoilHandler()
	switchPackages := apiServer.SwitchPlayerPackageHandler()

	// Create a handler that routes between Stream and Fiber
	mainHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Check if server is ready, but allow /live and /api/system/health
		if !apiServer.IsReady() && path != "/live" && path != "/api/system/health" && !strings.HasPrefix(path, "/api/auth/config") {
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("503 Service Unavailable: Server is initializing"))
			return
		}

		// Route profiler requests if enabled
		if configGetter().ProfilerEnabled && strings.HasPrefix(path, "/debug/pprof") {
			http.DefaultServeMux.ServeHTTP(w, r)
			return
		}

		// Serve multi-gigabyte Switch packages without buffering in the Fiber adapter.
		if strings.HasPrefix(path, api.FoilPath) {
			foil.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, api.SwitchPlayerPackagePath) || strings.HasPrefix(path, api.SwitchPlayerBundlePath) {
			switchPackages.ServeHTTP(w, r)
			return
		}
		if isGameDownloadStreamPath(path) {
			serveGameDownloadStream(w, r, app)
			return
		}
		// Route stream requests directly to stream handler
		if isDirectFileStreamPath(path) {
			streamHTTPHandler.ServeHTTP(w, r)
			return
		}
		if path == api.OverTheAirLineupPath || path == api.OverTheAirStreamPath ||
			(path == "/api/tater/local/stream" && r.URL.Query().Has("xbox_tuner")) {
			overTheAirHTTPHandler.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, "/api/tater/local/stream") {
			localStreamHTTPHandler.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, "/api/tater/tv/channel/") {
			taterTVStreamHTTPHandler.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, "/api/tater/bumpers/file/") {
			taterBumperStreamHTTPHandler.ServeHTTP(w, r)
			return
		}

		// Route SSE log stream directly — bypasses adaptor.FiberApp which
		// blocks forever on streaming responses (calls Response.Body() which
		// reads the SSE pipe until EOF that never comes).
		if path == "/api/logs/stream" {
			apiServer.ServeLogsSSE(w, r)
			return
		}
		if path == "/api/queue/stream" {
			apiServer.ServeQueueSSE(w, r)
			return
		}
		if path == "/api/health/stream" {
			apiServer.ServeHealthSSE(w, r)
			return
		}

		// Route all other requests to Fiber handler
		fiberHTTPHandler.ServeHTTP(w, r)
	})

	// Create and configure the HTTP server
	return &http.Server{
		Addr:         listenAddress(port),
		Handler:      mainHandler,
		IdleTimeout:  time.Minute * 5,
		WriteTimeout: time.Minute * 30,
		ReadTimeout:  time.Minute * 5,
	}
}

// Allow isolated app tests without changing the normal LAN server or its
// advertised host. A local test instance also skips display discovery.
func loopbackOnly() bool {
	return os.Getenv("TATER_TUBE_SERVER_LOOPBACK_ONLY") == "1"
}

func listenAddress(port int) string {
	if loopbackOnly() {
		return fmt.Sprintf("127.0.0.1:%d", port)
	}
	return fmt.Sprintf(":%d", port)
}

func isDirectFileStreamPath(path string) bool {
	return path == "/api/files/stream" || strings.HasPrefix(path, "/api/files/stream/")
}
