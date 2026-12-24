package api

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/arrs"
	"github.com/TaterTotterson/tater-tube-server/internal/auth"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/health"
	"github.com/TaterTotterson/tater-tube-server/internal/importer"
	"github.com/TaterTotterson/tater-tube-server/internal/metadata"
	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem/segcache"
	"github.com/TaterTotterson/tater-tube-server/internal/pool"
	"github.com/TaterTotterson/tater-tube-server/internal/progress"
	"github.com/TaterTotterson/tater-tube-server/internal/taterfoil"
	"github.com/TaterTotterson/tater-tube-server/internal/updater"
	"github.com/TaterTotterson/tater-tube-server/internal/version"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"golang.org/x/sync/singleflight"
)

// Config represents API server configuration
type Config struct {
	Prefix    string // API path prefix (default: "/api")
	Processor bool
	DataDir   string // Persistent directory containing config.yaml
}

// DefaultConfig returns default API configuration
func DefaultConfig() *Config {
	return &Config{
		Prefix: "/api",
	}
}

// Server represents the API server
type Server struct {
	retroArt            retroArtState
	games               gamelibrary.Library
	gamePlayback        gamePlaybackTracker
	foil                taterfoil.Store
	gameStorageErr      error
	publicAccessMu      sync.Mutex
	publicVideo         publicVideoCache
	config              *Config
	queueRepo           *database.Repository
	healthRepo          *database.HealthRepository
	authService         *auth.Service
	userRepo            *database.UserRepository
	configManager       ConfigManager
	metadataReader      *metadata.MetadataReader
	metadataService     *metadata.MetadataService
	nzbFilesystem       *nzbfilesystem.NzbFilesystem
	healthWorker        *health.HealthWorker
	librarySyncWorker   *health.LibrarySyncWorker
	importerService     *importer.Service
	poolManager         pool.Manager
	arrsService         *arrs.Service
	startTime           time.Time
	progressBroadcaster *progress.ProgressBroadcaster
	streamTracker       *StreamTracker
	cacheSource         *segcache.Source
	logFilePath         string
	migrationRepo       *database.ImportMigrationRepository
	updater             updater.Updater
	ready               atomic.Bool

	speedtest     *speedtestCoordinator
	speedtestOnce sync.Once

	// stremioPlayGroup coalesces concurrent Stremio plays of the same title (download once).
	stremioPlayGroup singleflight.Group

	tvGuidePlannerCancel           context.CancelFunc
	localLibraryScanCtx            context.Context
	localLibraryScanCancel         context.CancelFunc
	libraryOptimizerCancel         context.CancelFunc
	libraryOptimizer               *libraryOptimizerService
	processingCoordinator          *taterProcessingCoordinator
	processorWorkspace             processorWorkspace
	libraryCleanup                 libraryCleanupStore
	mediaMarkerCancel              context.CancelFunc
	mediaMarkers                   *taterMediaMarkerService
	seekPreviews                   *taterSeekPreviewService
	localLibraryScanWake           chan struct{}
	localLibraryMonitorWake        chan struct{}
	localLibraryRealtimeScanWake   chan struct{}
	localLibraryRealtimeMu         sync.Mutex
	localLibraryRealtimeCategories map[string]struct{}
	localLibraryMonitorMu          sync.RWMutex
	localLibraryMonitorStatus      taterLocalLibraryMonitorStatus
	taterPlayerHomeCacheMu         sync.RWMutex
	taterPlayerHomeCache           map[string]taterPlayerHomeCacheEntry
	taterPlayerHomeRefreshes       map[string]*taterPlayerHomeRefresh
	taterCorePlaybackGrants        sync.Map
	taterDisplaySatellites         sync.Map
	taterDisplayDeliveries         sync.Map
	taterDisplayWake               chan taterDisplayWork
	taterDisplayStartOnce          sync.Once
	taterDisplayStartErr           error
	taterDisplayRuntime            *taterDisplayRuntime
}

// NewServer creates a new API server that can optionally register routes on the provided mux (for backwards compatibility)
func NewServer(
	apiConfig *Config,
	queueRepo *database.Repository,
	healthRepo *database.HealthRepository,
	authService *auth.Service,
	userRepo *database.UserRepository,
	configManager ConfigManager,
	metadataReader *metadata.MetadataReader,
	metadataService *metadata.MetadataService,
	nzbFilesystem *nzbfilesystem.NzbFilesystem,
	poolManager pool.Manager,
	importService *importer.Service,
	arrsService *arrs.Service,
	progressBroadcaster *progress.ProgressBroadcaster,
	streamTracker *StreamTracker,
	cacheSource *segcache.Source,
) *Server {
	if apiConfig == nil {
		apiConfig = DefaultConfig()
	}

	server := &Server{
		config:                         apiConfig,
		queueRepo:                      queueRepo,
		healthRepo:                     healthRepo,
		authService:                    authService,
		userRepo:                       userRepo,
		configManager:                  configManager,
		metadataReader:                 metadataReader,
		metadataService:                metadataService,
		nzbFilesystem:                  nzbFilesystem,
		importerService:                importService, // Will be set later via SetImporterService
		poolManager:                    poolManager,
		arrsService:                    arrsService,
		startTime:                      time.Now(),
		progressBroadcaster:            progressBroadcaster,
		streamTracker:                  streamTracker,
		cacheSource:                    cacheSource,
		speedtest:                      newSpeedtestCoordinator(),
		processingCoordinator:          newTaterProcessingCoordinator(),
		updater:                        updater.Default(),
		localLibraryScanWake:           make(chan struct{}, 1),
		localLibraryMonitorWake:        make(chan struct{}, 1),
		localLibraryRealtimeScanWake:   make(chan struct{}, 1),
		localLibraryRealtimeCategories: map[string]struct{}{},
		taterDisplayWake:               make(chan taterDisplayWork, 64),
	}

	if importService != nil {
		importService.SetPlaybackSignal(server.BackgroundPlayback())
	}

	// Wire stream-activity ↔ pool admission. Streams notify the pool when they
	// start/stop; the pool reads the active stream count to pick its
	// adaptive import cap.
	if poolManager != nil && streamTracker != nil {
		streamTracker.SetChangeNotifier(poolManager)
		poolManager.SetStreamSource(streamTracker)
	}

	if configManager != nil {
		if server.config.Processor {
			policy := server.processorPolicy()
			if err := readProcessorState(server.processorPolicyPath(), &policy); err != nil {
				slog.Warn("Unable to load Processor queue options", "error", err)
			} else {
				policy.MarkerJobs = min(taterMediaMarkerMaxWorkers, max(1, policy.MarkerJobs))
				server.processorWorkspace.policy.Store(&policy)
			}
		}
		server.libraryOptimizer = newLibraryOptimizerService(server)
		server.mediaMarkers = newTaterMediaMarkerService(server)
		server.seekPreviews = newTaterSeekPreviewService(server)
		configManager.OnConfigChange(func(oldConfig, newConfig *config.Config) {
			if !server.config.Processor && taterTVGuideConfigChanged(oldConfig, newConfig) {
				taterTVResetGuideForConfig(oldConfig)
				taterTVResetGuideForConfig(newConfig)
				taterTVResetHLS()
			}
			if taterLocalLibraryAutomationConfigChanged(oldConfig, newConfig) {
				select {
				case server.localLibraryScanWake <- struct{}{}:
				default:
				}
				select {
				case server.localLibraryMonitorWake <- struct{}{}:
				default:
				}
			}
			libraryPoliciesChanged := server.config.Processor && taterLocalLibraryAutomationConfigChanged(oldConfig, newConfig)
			if libraryPoliciesChanged {
				server.mediaMarkers.cancelCurrent()
				server.seekPreviews.cancelCurrent()
			}
			if oldConfig == nil || newConfig == nil || libraryPoliciesChanged ||
				boolValue(oldConfig.MediaMarkers.Enabled, true) != boolValue(newConfig.MediaMarkers.Enabled, true) {
				server.mediaMarkers.configChanged(newConfig)
			}
			if taterSeekPreviewsEnabled(oldConfig) != taterSeekPreviewsEnabled(newConfig) || libraryPoliciesChanged {
				server.seekPreviews.configChanged(newConfig)
			}
		})
		if !server.config.Processor {
			ctx, cancel := context.WithCancel(context.Background())
			server.tvGuidePlannerCancel = cancel
			go server.runTVGuidePlanner(ctx)
		}
		localScanCtx, localScanCancel := context.WithCancel(context.Background())
		server.localLibraryScanCtx = localScanCtx
		server.localLibraryScanCancel = localScanCancel
		if server.config.Processor {
			go server.runProcessorReporting(localScanCtx)
		}
		if !server.config.Processor {
			server.startGameLibrary(localScanCtx)
		}
		go server.runLocalLibraryScanner(localScanCtx)
		go server.runLocalLibraryMonitor(localScanCtx)
		optimizerCtx, optimizerCancel := context.WithCancel(context.Background())
		server.libraryOptimizerCancel = optimizerCancel
		go server.libraryOptimizer.runAutomatic(optimizerCtx)
		markerCtx, markerCancel := context.WithCancel(context.Background())
		server.mediaMarkerCancel = markerCancel
		go func() {
			if server.config.Processor {
				server.libraryOptimizer.tryAutomatic(optimizerCtx)
			}
			go server.mediaMarkers.run(markerCtx)
			server.seekPreviews.run(localScanCtx)
		}()
	}

	return server
}

// SetHealthWorker sets the health worker reference for the server
func (s *Server) SetHealthWorker(healthWorker *health.HealthWorker) {
	s.healthWorker = healthWorker
}

// SetLibrarySyncWorker sets the library sync worker reference for the server
func (s *Server) SetLibrarySyncWorker(librarySyncWorker *health.LibrarySyncWorker) {
	s.librarySyncWorker = librarySyncWorker
}

// SetLogFilePath sets the path to the JSON log file used by the logs endpoints.
func (s *Server) SetLogFilePath(path string) {
	s.logFilePath = path
}

// SetMigrationRepo sets the migration repository used by the migrate-symlinks endpoint.
func (s *Server) SetMigrationRepo(repo *database.ImportMigrationRepository) {
	s.migrationRepo = repo
}

// SetReady sets the server as ready to accept requests
func (s *Server) SetReady(ready bool) {
	s.ready.Store(ready)
}

// IsReady returns true if the server is ready to accept requests
func (s *Server) IsReady() bool {
	return s.ready.Load()
}

func (s *Server) requireAuthWhenEnabled(skipPaths []string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		for _, skipPath := range skipPaths {
			if strings.HasPrefix(c.Path(), skipPath) {
				return c.Next()
			}
		}

		loginRequired := s.isPasswordLoginRequired()
		if !loginRequired {
			return c.Next()
		}

		if !s.attachPasswordSessionUser(c) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"success": false,
				"message": "Authentication required",
			})
		}
		return c.Next()
	}
}

// SetupFiberRoutes configures API routes directly on the Fiber app
func (s *Server) SetupRoutes(app *fiber.App) {
	api := app.Group(s.config.Prefix)
	api.Get("/workspace", s.handleWorkspaceRole)
	if s.config.Processor {
		s.setupWorkspaceMiddleware(api)
		s.setupProcessingRoutes(api)
		s.setupAuthRoutes(api)
		api.Get("/logs", s.handleGetLogs)
		api.Get("/system/browse", s.handleSystemBrowse)
		api.Get("/system/transcoding-status", s.handleGetTranscodingStatus)
		api.Get("/system/transcoding-detect", s.handleDetectTranscodingHardware)
		api.Post("/arrs/instances/test", s.handleTestArrsConnection)
		api.Post("/local-media/tmdb/test", s.handleLocalMediaTMDBTest)
		api.Get("/local-media/library", s.handleLocalMediaLibrary)
		api.Get("/local-media/scan", s.handleLocalMediaScanStatus)
		api.Post("/local-media/scan", s.handleLocalMediaScan)
		api.All("/*", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusNotFound) })
		return
	}
	app.Use("/sabnzbd", s.handleSABnzbd)
	api.Post("/processing-nodes/report", s.handleProcessingNodeReport)

	// Public endpoints (authentication handled inside or not required)
	api.Post("/import/file", s.handleManualImportFile)
	api.Post("/arrs/webhook", s.handleArrsWebhook)
	api.Get("/tater/server", s.handleTaterServerInfo)
	api.Post("/tater/players/pair", s.handleTaterPairPlayer)
	xbox := netISOService{socket: netiso.Socket, root: netiso.ShareRoot(netiso.Root)}
	api.Get("/v1/player/netiso", xbox.player(s))
	api.Post("/v1/player/games/playback", s.handleGamePlaybackReport)
	s.setupGamePlayers(api)
	s.setupPublicAccessPlayers(api)
	api.Get("/v1/player/home", s.handleTaterPlayerHome)
	api.Get("/v1/player/library", s.handleTaterPlayerLibrary)
	api.Post("/v1/player/capabilities", s.handleTaterPlayerCapabilities)
	api.Post("/v1/player/playback/sessions", s.handleTaterPlayerPlaybackSession)
	api.Get("/v1/player/seek-preview", s.handleTaterPlayerSeekPreview)
	api.Get("/v1/player/artwork/local", s.handleTaterPlayerLocalArtwork)
	api.Get("/v1/player/artwork/discovery", s.handleTaterDiscoveryArtwork)
	api.Get("/v1/player/artwork/channel-logo", s.handleTaterTVChannelLogo)
	api.Post("/tater/core/pair", s.handleTaterPairCore)
	api.Get("/tater/core/context", s.handleTaterCoreContext)
	api.Get("/tater/core/candidates", s.handleTaterCoreCandidates)
	api.Post("/tater/core/playback/resolve", s.handleTaterCoreResolvePlayback)
	api.Post("/tater/core/playback/state", s.handleTaterCorePlaybackState)
	api.Post("/tater/core/recommendations", s.handleTaterCoreSaveRecommendations)
	api.Get("/tater/core/tts/requests", s.handleTaterCoreClaimTTSRequests)
	api.Post("/tater/core/tts/requests/:id/complete", s.handleTaterCoreCompleteTTSRequest)
	api.Post("/tater/viewing/events", s.handleTaterSaveViewingEvent)
	api.Get("/tater/recommendations", s.handleTaterPlayerRecommendations)
	api.Post("/tater/retro/pick-art", s.handleRetroPickArt)
	api.Post("/tater/core/retro-art/claim", s.handleRetroArtClaim)
	api.Post("/tater/core/retro-art/complete", s.handleRetroArtComplete)
	api.Post("/tater/recommendations/:id/feedback", s.handleTaterRecommendationFeedback)
	api.Post("/tater/tts/requests", s.handleTaterPlayerCreateTTSRequest)
	api.Get("/tater/tts/requests/:id", s.handleTaterPlayerTTSRequest)
	api.Get("/tater/tts/requests/:id/audio", s.handleTaterPlayerTTSAudio)
	api.Delete("/tater/tts/requests/:id", s.handleTaterPlayerCancelTTSRequest)
	api.Get("/tater/usenet/status", s.handleTaterUsenetStatus)
	api.Get("/tater/usenet/catalog", s.handleTaterUsenetCatalog)
	api.Get("/tater/bumpers/settings", s.handleTaterBumperSettings)
	api.Get("/tater/bumpers/next", s.handleTaterBumperNext)
	api.Get("/tater/usenet/items", s.handleTaterUsenetItems)
	api.Get("/tater/usenet/search", s.handleTaterUsenetSearch)
	api.Get("/tater/usenet/discover", s.handleTaterUsenetDiscover)
	api.Get("/tater/usenet/trending", s.handleTaterUsenetTrending)
	api.Post("/tater/usenet/play", s.handleTaterUsenetPlay)
	api.Get("/tater/streams/active", s.handleTaterActiveStreams)
	api.Post("/tater/streams/active/stop", s.handleTaterStopActiveStreams)
	api.Delete("/tater/streams/active", s.handleTaterStopActiveStreams)
	api.Get("/tater/playstate/continue", s.handleTaterPlayStateContinue)
	api.Post("/tater/playstate/next", s.handleTaterPlayStateNext)
	api.Post("/tater/playstate", s.handleTaterPlayStateSave)
	api.Delete("/tater/playstate", s.handleTaterPlayStateClear)
	api.Get("/tater/music/libraries", s.handleTaterMusicLibraries)
	api.Get("/tater/music/albums", s.handleTaterMusicAlbums)
	api.Get("/tater/music/tracks", s.handleTaterMusicTracks)
	api.Get("/tater/music/catalog", s.handleTaterMusicCatalog)
	api.Get("/tater/music/artwork", s.handleTaterMusicArtwork)
	api.Get("/tater/tv/lineup", s.handleTaterTVLineup)
	api.Get("/tater/tv/commercials/file", s.handleTaterTVCommercialFile)
	api.Get("/tater/tv/bumpers/file", s.handleTaterTVBumperFile)

	s.setupWorkspaceMiddleware(api)

	api.Get("/public-access", s.handlePublicAccess)
	api.Post("/public-access", s.handlePublicAccess)
	api.Get("/game-library/netiso", xbox.settings)
	api.Post("/game-library/netiso", xbox.settings)
	mister := netISOService{socket: netiso.Socket, route: netiso.MiSTerPath}
	api.Get("/game-library/mister", mister.settings)
	api.Post("/game-library/mister", mister.settings)
	connectX := netISOService{socket: netiso.Socket, route: netiso.ConnectXPath}
	api.Get("/game-library/xbox360", connectX.settings)
	api.Post("/game-library/xbox360", connectX.settings)
	romShare := netISOService{socket: netiso.Socket, route: netiso.ROMSharePath}
	api.Get("/game-library/rom-share", romShare.settings)
	api.Post("/game-library/rom-share", romShare.settings)
	api.Get("/game-library/tater-foil", s.foilSettings)
	api.Post("/game-library/tater-foil", s.foilSettings)
	api.Get("/game-library", s.handleGameDashboard)
	api.Post("/game-library", s.handleGameDashboard)
	api.Get("/game-library/now-playing", s.handleActiveGames)
	api.Get("/game-library/now-playing/artwork/:id", s.handleActiveGameArtwork)
	api.Post("/game-library/taterpak", s.handleGamePacking)
	api.Get("/game-library/taterpak", s.handleGamePacking)
	api.Post("/game-library/taterpak/switch-keys", s.handleSwitchKeysUpload)
	api.Get("/game-library/taterpak/:id/:format", s.handleGameDownload)
	api.Get("/tater/players", s.handleTaterPlayers)
	api.Post("/tater/players/codes", s.handleTaterCreatePairingCode)
	api.Patch("/tater/players/:id", s.handleTaterUpdatePlayer)
	api.Delete("/tater/players/:id", s.handleTaterRevokePlayer)
	api.Get("/tater/core/admin", s.handleTaterAdminState)
	api.Post("/tater/core/codes", s.handleTaterCreateCorePairingCode)
	api.Delete("/tater/core/connections/:id", s.handleTaterRevokeCore)
	api.Delete("/tater/viewing/history", s.handleTaterClearViewingHistory)
	api.Get("/tube-tv/commercials", s.handleTubeTVCommercialLibrary)
	api.Get("/tube-tv/bumpers", s.handleTubeTVBumperLibrary)
	api.Get("/tater-bumpers", s.handleTaterBumperLibrary)
	api.Get("/tube-tv/local-library", s.handleTubeTVLocalLibrary)
	api.Get("/tube-tv/logos/search", s.handleTubeTVLogoSearch)
	api.Get("/tube-tv/guide", s.handleTubeTVGuide)
	api.Get("/local-media/library", s.handleLocalMediaLibrary)
	api.Get("/local-media/scan", s.handleLocalMediaScanStatus)
	api.Post("/local-media/scan", s.handleLocalMediaScan)
	api.Get("/local-media/music/artwork", s.handleLocalMediaMusicArtwork)
	api.Post("/local-media/music/artwork/refresh", s.handleLocalMediaMusicArtworkRefresh)
	api.Patch("/local-media/music/artwork", s.handleLocalMediaMusicArtworkUpdate)
	api.Get("/local-media/video/artwork", s.handleLocalMediaVideoArtwork)
	api.Post("/local-media/video/artwork/refresh", s.handleLocalMediaVideoArtworkRefresh)
	api.Post("/local-media/tmdb/test", s.handleLocalMediaTMDBTest)
	api.Post("/tube-tv/guide/rebuild", s.handleTubeTVGuideRebuild)
	api.Post("/tube-tv/commercials/category", s.handleTubeTVCreateCommercialCategory)
	api.Post("/tube-tv/commercials/upload", s.handleTubeTVUploadCommercials)
	api.Delete("/tube-tv/commercials/file", s.handleTubeTVDeleteCommercialFile)
	api.Delete("/tube-tv/commercials/category", s.handleTubeTVDeleteCommercialCategory)
	api.Post("/tube-tv/bumpers/group", s.handleTubeTVCreateBumperGroup)
	api.Post("/tube-tv/bumpers/upload", s.handleTubeTVUploadBumpers)
	api.Delete("/tube-tv/bumpers/file", s.handleTubeTVDeleteBumperFile)
	api.Delete("/tube-tv/bumpers/group", s.handleTubeTVDeleteBumperGroup)
	api.Post("/tater-bumpers/upload", s.handleTaterBumperUpload)
	api.Delete("/tater-bumpers/file", s.handleTaterBumperDeleteFile)

	// Queue endpoints
	api.Get("/queue", s.handleListQueue)
	api.Get("/queue/stats", s.handleGetQueueStats)
	api.Get("/queue/stats/history", s.handleGetQueueHistoricalStats)
	// Note: /queue/stream and /health/stream are served by ServeQueueSSE/ServeHealthSSE
	// at the HTTP server level (setup.go) — bypasses adaptor.FiberApp for correct SSE streaming.
	api.Delete("/queue/completed", s.handleClearCompletedQueue)
	api.Delete("/queue/failed", s.handleClearFailedQueue)
	api.Delete("/queue/pending", s.handleClearPendingQueue)
	api.Delete("/queue/bulk", s.handleDeleteQueueBulk)
	api.Post("/queue/bulk/restart", s.handleRestartQueueBulk)
	api.Post("/queue/bulk/cancel", s.handleCancelQueueBulk)
	api.Patch("/queue/bulk/priority", s.handleBulkUpdateQueuePriority)
	api.Post("/queue/upload", s.handleUploadToQueue)
	api.Post("/queue/upload-nzblnk", s.handleUploadNZBLnk)
	api.Post("/queue/upload-by-name", s.handleSearchNZBByName)
	api.Post("/queue/test", s.handleAddTestQueueItem)
	api.Get("/queue/:id", s.handleGetQueue)
	api.Delete("/queue/:id", s.handleDeleteQueue)
	api.Post("/queue/:id/retry", s.handleRetryQueue)
	api.Post("/queue/:id/cancel", s.handleCancelQueue)
	api.Patch("/queue/:id/priority", s.handleUpdateQueueItemPriority)
	api.Get("/queue/:id/download", s.handleDownloadNZB)

	// Health endpoints
	api.Get("/health", s.handleListHealth)
	api.Post("/health/bulk/delete", s.handleDeleteHealthBulk)
	api.Post("/health/bulk/restart", s.handleRestartHealthChecksBulk)
	api.Post("/health/bulk/repair", s.handleRepairHealthBulk)
	api.Get("/health/corrupted", s.handleListCorrupted)
	api.Get("/health/stats", s.handleGetHealthStats)
	api.Delete("/health/cleanup", s.handleCleanupHealth)
	api.Post("/health/reset-all", s.handleResetAllHealthChecks)
	api.Post("/health/regenerate-symlinks", s.handleRegenerateLibraryFiles)
	api.Post("/health/check", s.handleAddHealthCheck)
	api.Get("/health/worker/status", s.handleGetHealthWorkerStatus)
	api.Post("/health/:id/repair", s.handleRepairHealth)
	api.Post("/health/:id/unmask", s.handleUnmaskHealth)
	api.Post("/health/:id/check-now", s.handleDirectHealthCheck)
	api.Post("/health/:id/priority", s.handleSetHealthPriority)
	api.Post("/health/:id/cancel", s.handleCancelHealthCheck)
	api.Get("/health/:id", s.handleGetHealth)
	api.Delete("/health/:id", s.handleDeleteHealth)

	// Library sync endpoints
	api.Get("/health/library-sync/status", s.handleGetLibrarySyncStatus)
	api.Get("/health/library-sync/needed", s.handleGetSyncNeeded)
	api.Post("/health/library-sync/start", s.handleStartLibrarySync)
	api.Post("/health/library-sync/cancel", s.handleCancelLibrarySync)
	api.Post("/health/library-sync/dry-run", s.handleDryRunLibrarySync)

	api.Get("/files/info", s.handleGetFileMetadata)
	api.Get("/files/active-streams", s.handleGetActiveStreams)
	api.Get(dashboardArtworkPath+":key", s.handleDashboardPoster)
	api.Get(dashboardPreviewPath+":key/:frame", s.handleDashboardPreview)
	api.Delete("/files/active-streams/:id", s.handleKillStream)
	api.Get("/files/streams/history", s.handleGetStreamHistory)
	api.Get("/files/export-nzb", s.handleExportMetadataToNZB)
	api.Post("/files/export-batch", s.handleBatchExportNZB)
	// Note: /files/stream is handled by StreamHandler at HTTP server level

	api.Post("/import/scan", s.handleStartManualScan)
	api.Get("/logs", s.handleGetLogs)
	// Note: /logs/stream is handled by ServeLogsSSE at HTTP server level (bypasses adaptor)

	api.Get("/import/scan/status", s.handleGetScanStatus)
	api.Delete("/import/scan", s.handleCancelScan)
	api.Get("/import/history", s.handleGetImportHistory)
	api.Delete("/import/history", s.handleClearImportHistory)
	// System endpoints
	api.Get("/system/stats", s.handleGetSystemStats)
	api.Get("/system/health", s.handleGetSystemHealth)
	api.Get("/system/browse", s.handleSystemBrowse)
	api.Get("/system/pool/metrics", s.handleGetPoolMetrics)
	api.Get("/system/provider-stats", s.handleGetProviderHistoricalStats)
	api.Get("/system/provider-speed-history", s.handleGetProviderSpeedHistory)
	api.Get("/system/indexer-stats", s.handleGetIndexerStats)
	api.Get("/system/transcoding-status", s.handleGetTranscodingStatus)
	api.Get("/system/transcoding-detect", s.handleDetectTranscodingHardware)
	api.Get("/system/upscaling-detect", s.handleDetectUpscalingCompatibility)
	api.Get("/system/hdr-enhancement-detect", s.handleDetectHDREnhancementCompatibility)
	api.Delete("/system/indexer-stats/cleanup", s.handleCleanupIndexerStats)
	api.Post("/system/stats/reset", s.handleResetSystemStats)
	api.Post("/system/cleanup", s.handleSystemCleanup)
	api.Post("/system/restart", s.handleSystemRestart)

	// Update endpoints
	api.Get("/system/update/status", s.handleGetUpdateStatus)
	api.Post("/system/update/apply", s.handleApplyUpdate)

	s.setupProcessingRoutes(api)

	// Provider management endpoints
	api.Post("/providers/test", s.handleTestProvider)
	api.Post("/providers/:id/speedtest", s.handleTestProviderSpeed)
	api.Post("/providers/:id/tune-pipeline", s.handleTunePipeline)
	api.Post("/providers", s.handleCreateProvider)
	api.Put("/providers/reorder", s.handleReorderProviders)
	api.Put("/providers/:id", s.handleUpdateProvider)
	api.Post("/providers/:id/reset-quota", s.handleResetProviderQuota)
	api.Delete("/providers/:id", s.handleDeleteProvider)

	// Configuration-based instance endpoints
	api.Get("/arrs/instances", s.handleListArrsInstances)
	api.Get("/arrs/instances/:type/:name", s.handleGetArrsInstance)
	api.Post("/arrs/instances/test", s.handleTestArrsConnection)
	api.Get("/arrs/stats", s.handleGetArrsStats)
	api.Get("/arrs/health", s.handleGetArrsHealth)
	api.Post("/arrs/webhook/register", s.handleRegisterArrsWebhooks)
	api.Post("/arrs/download-client/register", s.handleRegisterArrsDownloadClients)
	api.Post("/arrs/download-client/test", s.handleTestArrsDownloadClients)

	s.setupAuthRoutes(api)
}

func (s *Server) setupWorkspaceMiddleware(api fiber.Router) {
	cfg := s.configManager.GetConfig()

	// Apply global middleware — derive allowed CORS origins from COOKIE_DOMAIN env var,
	// explicit api.allowed_origins config, or fall back to wildcard.
	corsOrigins := "*"

	if cookieDomain := os.Getenv("COOKIE_DOMAIN"); cookieDomain != "" {
		// Allow both http and https on the configured domain
		corsOrigins = "http://" + cookieDomain + ",https://" + cookieDomain
	}

	if cfg != nil && len(cfg.API.AllowedOrigins) > 0 {
		// Explicit config overrides the env-derived value
		corsOrigins = strings.Join(cfg.API.AllowedOrigins, ",")
	}

	loginRequired := s.isPasswordLoginRequired()
	allowCredentials := loginRequired && corsOrigins != "*"

	api.Use(cors.New(cors.Config{
		AllowOrigins:     corsOrigins,
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization",
		AllowMethods:     "GET, POST, PUT, PATCH, DELETE, OPTIONS",
		AllowCredentials: allowCredentials,
	}))
	api.Use(recover.New())

	skipAuthPaths := []string{
		s.config.Prefix + "/auth/login",
		s.config.Prefix + "/auth/register",
		s.config.Prefix + "/auth/registration-status",
		s.config.Prefix + "/auth/config",
	}
	api.Use(s.requireAuthWhenEnabled(skipAuthPaths))
}

func (s *Server) setupProcessingRoutes(api fiber.Router) {
	api.Get("/system/library-optimizer-detect", s.handleDetectLibraryOptimizerCapabilities)
	api.Get("/config", s.handleGetConfig)
	if !s.config.Processor {
		api.Put("/config", s.handleUpdateConfig)
	}
	api.Patch("/config/:section", s.handlePatchConfigSection)
	api.Post("/config/reload", s.handleReloadConfig)
	api.Post("/config/validate", s.handleValidateConfig)
	api.Get("/library-optimizer/status", s.handleLibraryOptimizerStatus)
	api.Get("/library-optimizer/history", s.handleLibraryOptimizerHistory)
	api.Post("/library-optimizer/analyze", s.handleLibraryOptimizerAnalyze)
	api.Post("/library-optimizer/start", s.handleLibraryOptimizerStart)
	api.Patch("/library-optimizer/pause", s.handleLibraryOptimizerPause)
	api.Delete("/library-optimizer", s.handleLibraryOptimizerCancel)
	api.Get("/media-markers/status", s.handleMediaMarkerStatus)
	api.Post("/media-markers/scan", s.handleMediaMarkerScan)
	api.Get("/seek-previews/status", s.handleTaterSeekPreviewStatus)
	api.Post("/seek-previews/scan", s.handleTaterSeekPreviewScan)

	api.Get("/library-cleanup", s.handleLibraryCleanupList)
	api.Post("/library-cleanup/:id/match", s.handleLibraryCleanupMatch)
	api.Post("/library-cleanup/:id/action", s.handleLibraryCleanupAction)
	if s.config.Processor {
		api.Get("/processor/overview", s.handleProcessorOverview)
		api.Get("/processor/policy", s.handleProcessorPolicy)
		api.Patch("/processor/policy", s.handleUpdateProcessorPolicy)
		api.Get("/processor/link", s.handleProcessorLink)
		api.Put("/processor/link", s.handleUpdateProcessorLink)
	} else {
		api.Get("/processing-nodes", s.handleProcessingNodes)
		api.Post("/processing-nodes", s.handleCreateProcessingNode)
		api.Delete("/processing-nodes/:id", s.handleRevokeProcessingNode)
	}
}

func (s *Server) setupAuthRoutes(api fiber.Router) {
	// Direct authentication endpoints — rate-limited to prevent brute-force attacks
	authLimiter := limiter.New(limiter.Config{
		Max:        10,
		Expiration: 1 * time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return RespondError(c, fiber.StatusTooManyRequests, "TOO_MANY_REQUESTS",
				"Too many login attempts. Please wait a minute before trying again.", "")
		},
	})
	api.Post("/auth/login", authLimiter, s.handleDirectLogin)
	api.Post("/auth/register", authLimiter, s.handleRegister)
	api.Post("/auth/reset-admin-password", authLimiter, s.handleResetAdminPassword)
	api.Delete("/auth/password", s.handleClearServerPassword)
	api.Get("/auth/registration-status", s.handleCheckRegistration)
	api.Get("/auth/config", s.handleGetAuthConfig)

	// Protected API endpoints for user management (authentication already handled globally)
	api.Get("/user", s.handleAuthUser)
	api.Post("/user/refresh", s.handleAuthRefresh)
	api.Post("/user/logout", s.handleAuthLogout)
	api.Post("/user/api-key/regenerate", s.handleRegenerateAPIKey)
	api.Put("/user/password", s.handleChangeOwnPassword)
}

// Shutdown shuts down the API server and its managed resources
func (s *Server) Shutdown(ctx context.Context) {
	s.stopTaterDisplayDiscovery()
	if s.tvGuidePlannerCancel != nil {
		s.tvGuidePlannerCancel()
	}
	if s.localLibraryScanCancel != nil {
		s.localLibraryScanCancel()
	}
	if s.libraryOptimizerCancel != nil {
		s.libraryOptimizerCancel()
	}
	if s.mediaMarkerCancel != nil {
		s.mediaMarkerCancel()
	}
	if s.libraryOptimizer != nil {
		_ = s.libraryOptimizer.stop()
	}
	taterTVResetHLS()
	if s.speedtest != nil {
		s.speedtest.shutdown()
	}
}

func (s *Server) runTVGuidePlanner(ctx context.Context) {
	build := func() {
		if s.configManager == nil {
			return
		}
		cfg := s.configManager.GetConfig()
		maintainTaterTVHLS(cfg, time.Now())
		if cfg == nil || !taterTubeTVEnabled(cfg) {
			return
		}
		// Retain Tube TV's index-maintenance fallback for guide safety. Normal
		// new/changed media discovery belongs to the independent local-library
		// scanner and does not depend on Tube TV being enabled.
		var needed bool
		var message string
		if !s.processingPlaybackActive() {
			needed, message = taterLocalLibraryIndexNeedsMaintenance(cfg)
		}
		if needed {
			scanCfg := cfg.DeepCopy()
			previous, _ := readTaterLocalLibraryIndex(scanCfg)
			if !beginTaterLocalLibraryScan(scanCfg, message) {
				return
			}
			slog.InfoContext(ctx, "Maintaining local media index before refreshing Tube TV guide", "reason", message)
			index, err := runLocalScan(ctx, scanCfg, taterLocalLibraryScanRequest{}, s.BackgroundPlayback())
			if err != nil {
				slog.WarnContext(ctx, "Failed to maintain local media index", "error", err)
				return
			}
			changed := taterMediaMarkerChangedKeys(previous, index)
			s.mediaMarkers.requestFiles(changed)
			s.seekPreviews.request(false, changed)
			taterTVMarkGuideForLibraryRefresh(scanCfg, time.Now())
			cfg = scanCfg
		}
		if _, err := taterTVEnsureGuide(cfg, "", time.Now()); err != nil {
			slog.WarnContext(ctx, "Failed to refresh Tube TV guide", "error", err)
		}
	}

	build()
	ticker := time.NewTicker(taterTVGuidePlannerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			build()
		}
	}
}

// handleGetActiveStreams handles GET /api/files/active-streams
//
//	@Summary		List active streams
//	@Description	Returns all currently active playback sessions, including Tube TV HLS playback. Optionally filter by type=file.
//	@Tags			Files
//	@Produce		json
//	@Param			type	query		string	false	"Filter by source type (e.g. file)"
//	@Success		200		{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/files/active-streams [get]
func (s *Server) handleGetActiveStreams(c *fiber.Ctx) error {
	if s.streamTracker == nil {
		return RespondSuccess(c, []nzbfilesystem.ActiveStream{})
	}

	streams := s.streamTracker.GetActive()

	// Check for filter parameter
	filterType := c.Query("type") // e.g., type=file

	if filterType == "file" {
		filteredStreams := make([]nzbfilesystem.ActiveStream, 0)
		for _, stream := range streams {
			if stream.Source == "API" || stream.Source == "Stremio" {
				filteredStreams = append(filteredStreams, stream)
			}
		}
		streams = filteredStreams
	}

	if c.Query("artwork") == "dashboard" {
		return RespondSuccess(c, s.streamTracker.dashboardStreams(streams))
	}
	return RespondSuccess(c, streams)
}

// getSystemInfo returns current system information
func (s *Server) getSystemInfo() SystemInfoResponse {
	uptime := time.Since(s.startTime)
	hostname, _ := os.Hostname()
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	return SystemInfoResponse{
		Version:   version.Version,
		GitCommit: version.GitCommit,
		StartTime: s.startTime,
		Uptime:    uptime.String(),
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		CPUs:      runtime.NumCPU(),
		Hostname:  hostname,
		MemAlloc:  memStats.Alloc,
		MemSys:    memStats.Sys,
	}
}

// checkSystemHealth performs a basic health check
func (s *Server) checkSystemHealth(ctx context.Context) SystemHealthResponse {
	components := make(map[string]ComponentHealth)
	overallStatus := "healthy"

	// Check database connectivity
	if _, err := s.queueRepo.GetQueueStats(ctx); err != nil {
		components["database"] = ComponentHealth{
			Status:  "unhealthy",
			Message: "Database connection failed",
			Details: err.Error(),
		}
		overallStatus = "unhealthy"
	} else {
		components["database"] = ComponentHealth{
			Status:  "healthy",
			Message: "Database connection OK",
		}
	}

	// Check health repository
	if _, err := s.healthRepo.GetHealthStats(ctx); err != nil {
		components["health_repository"] = ComponentHealth{
			Status:  "unhealthy",
			Message: "Health repository failed",
			Details: err.Error(),
		}
		if overallStatus != "unhealthy" {
			overallStatus = "degraded"
		}
	} else {
		components["health_repository"] = ComponentHealth{
			Status:  "healthy",
			Message: "Health repository OK",
		}
	}

	return SystemHealthResponse{
		Status:     overallStatus,
		Timestamp:  time.Now(),
		Components: components,
	}
}

// Library sync handler methods

// handleGetLibrarySyncStatus handles GET /api/health/library-sync/status
//
//	@Summary		Get library sync status
//	@Description	Returns the current status of the library sync worker.
//	@Tags			Health
//	@Produce		json
//	@Success		200	{object}	APIResponse
//	@Failure		503	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/health/library-sync/status [get]
func (s *Server) handleGetLibrarySyncStatus(c *fiber.Ctx) error {
	if s.librarySyncWorker == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Library sync worker not available",
		})
	}

	handlers := NewLibrarySyncHandlers(s.librarySyncWorker, s.configManager)
	return handlers.handleGetLibrarySyncStatus(c)
}

// handleStartLibrarySync handles POST /api/health/library-sync/start
//
//	@Summary		Start library sync
//	@Description	Triggers a library sync operation to reconcile the file system with the database.
//	@Tags			Health
//	@Produce		json
//	@Success		200	{object}	APIResponse
//	@Failure		503	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/health/library-sync/start [post]
func (s *Server) handleStartLibrarySync(c *fiber.Ctx) error {
	if s.librarySyncWorker == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Library sync worker not available",
		})
	}

	handlers := NewLibrarySyncHandlers(s.librarySyncWorker, s.configManager)
	return handlers.handleStartLibrarySync(c)
}

// handleCancelLibrarySync handles POST /api/health/library-sync/cancel
//
//	@Summary		Cancel library sync
//	@Description	Cancels an in-progress library sync operation.
//	@Tags			Health
//	@Produce		json
//	@Success		200	{object}	APIResponse
//	@Failure		503	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/health/library-sync/cancel [post]
func (s *Server) handleCancelLibrarySync(c *fiber.Ctx) error {
	if s.librarySyncWorker == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Library sync worker not available",
		})
	}

	handlers := NewLibrarySyncHandlers(s.librarySyncWorker, s.configManager)
	return handlers.handleCancelLibrarySync(c)
}

// handleDryRunLibrarySync handles POST /api/health/library-sync/dry-run
//
//	@Summary		Dry-run library sync
//	@Description	Simulates a library sync and returns what would be changed without applying it.
//	@Tags			Health
//	@Produce		json
//	@Success		200	{object}	APIResponse{data=DryRunSyncResult}
//	@Failure		503	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/health/library-sync/dry-run [post]
func (s *Server) handleDryRunLibrarySync(c *fiber.Ctx) error {
	if s.librarySyncWorker == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Library sync worker not available",
		})
	}

	handlers := NewLibrarySyncHandlers(s.librarySyncWorker, s.configManager)
	return handlers.handleDryRunLibrarySync(c)
}

// handleGetSyncNeeded handles GET /api/health/library-sync/needed
//
//	@Summary		Check if library sync is needed
//	@Description	Returns whether a library sync is needed based on current configuration state.
//	@Tags			Health
//	@Produce		json
//	@Success		200	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/health/library-sync/needed [get]
func (s *Server) handleGetSyncNeeded(c *fiber.Ctx) error {
	handlers := NewLibrarySyncHandlers(s.librarySyncWorker, s.configManager)
	return handlers.handleGetSyncNeeded(c)
}

// handleKillStream handles DELETE /api/files/active-streams/:id
//
//	@Summary		Kill active stream
//	@Description	Terminates an active NZB file stream by ID.
//	@Tags			Files
//	@Produce		json
//	@Param			id	path		string	true	"Stream ID"
//	@Success		200	{object}	APIResponse
//	@Failure		404	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/files/active-streams/{id} [delete]
func (s *Server) handleKillStream(c *fiber.Ctx) error {
	id := c.Params("id")
	if s.streamTracker == nil {
		return c.Status(404).JSON(fiber.Map{
			"success": false,
			"message": "Stream tracker not available",
		})
	}

	// Tube TV is a shared HLS session rather than a request-scoped reader, so
	// its tracker entry does not have a cancel function for KillStream to call.
	// Stop the paired player's complete playback ownership instead. This also
	// leaves the short explicit-stop tombstone that rejects late AppleCoreMedia
	// playlist reads after the user has left playback.
	if stream := s.streamTracker.GetStream(id); stream != nil && strings.TrimSpace(stream.PlayerID) != "" {
		stopped := stopTaterPlaybackForPlayer(
			stream.PlayerID,
			stream.UserName,
			s.streamTracker,
		)
		if stopped > 0 || s.streamTracker.GetStream(id) == nil {
			return c.JSON(fiber.Map{
				"success": true,
				"message": "Player playback terminated",
			})
		}
	}

	if s.streamTracker.KillStream(id) {
		return c.JSON(fiber.Map{
			"success": true,
			"message": "Stream termination requested",
		})
	}

	return c.Status(404).JSON(fiber.Map{
		"success": false,
		"message": "Stream not found or cannot be killed",
	})
}

// handleGetStreamHistory handles GET /api/files/streams/history
//
//	@Summary		Get stream history
//	@Description	Returns active and recently completed local/NZB file streams.
//	@Tags			Files
//	@Produce		json
//	@Success		200	{object}	APIResponse
//	@Security		BearerAuth
//	@Router			/files/streams/history [get]
func (s *Server) handleGetStreamHistory(c *fiber.Ctx) error {
	if s.streamTracker == nil {
		return c.JSON(fiber.Map{
			"success": true,
			"data":    []nzbfilesystem.ActiveStream{},
		})
	}

	return c.JSON(fiber.Map{
		"success": true,
		"data":    s.streamTracker.GetHistory(),
	})
}
