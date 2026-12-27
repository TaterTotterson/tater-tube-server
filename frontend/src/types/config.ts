// Configuration types that match the backend API structure

// Base configuration response from API
export interface ConfigResponse {
	server: ServerConfig;
	api: APIConfig;
	auth: AuthConfig;
	database: DatabaseConfig;
	metadata: MetadataConfig;
	streaming: StreamingConfig;
	transcoding: TranscodingConfig;
	upscaling: UpscalingConfig;
	hdr_enhancement: HDREnhancementConfig;
	library_optimizer: LibraryOptimizerConfig;
	media_markers: MediaMarkersConfig;
	seek_previews: SeekPreviewsConfig;
	health: HealthConfig;
	segment_cache: SegmentCacheConfig;
	import: ImportConfig;
	log: LogConfig;
	sabnzbd: SABnzbdConfig;
	arrs: ArrsConfig;
	stremio: StremioConfig;
	newznab: NewznabConfig;
	local_media: LocalMediaConfig;
	tube_tv: TubeTVConfig;
	over_the_air: OverTheAirConfig;
	tater_bumpers: TaterBumpersConfig;
	players: TaterPlayersConfig;
	providers: ProviderConfig[];
	api_key?: string;
	download_key?: string;
	profiler_enabled: boolean;
}

// HTTP server bind configuration
export interface ServerConfig {
	port: number;
	host?: string;
}

// API server configuration
export interface APIConfig {
	prefix: string;
}

// Authentication configuration
export interface AuthConfig {
	login_required: boolean;
}

// Database configuration
export interface DatabaseConfig {
	type: string;
	path: string;
	dsn: string;
}

// Metadata configuration
export interface MetadataConfig {
	root_path: string;
	delete_source_nzb_on_removal?: boolean;
	backup: MetadataBackupConfig;
}

export interface MetadataBackupConfig {
	enabled?: boolean;
	schedule: string; // cron expression (UTC)
	keep_backups: number;
	path: string;
}

// Failure masking configuration
export interface FailureMaskingConfig {
	enabled: boolean;
	threshold: number;
}

// Streaming configuration
export interface StreamingConfig {
	max_prefetch: number;
	failure_masking: FailureMaskingConfig;
}

// FFmpeg transcoding configuration
export interface TranscodingConfig {
	enabled: boolean | null;
	profile: "xbox_480p" | "crt_480p" | "hdmi_720p" | "hdmi_1080p" | "hdmi_4k" | string;
	hardware_acceleration:
		| "none"
		| "auto"
		| "vaapi"
		| "qsv"
		| "nvenc"
		| "videotoolbox"
		| "v4l2m2m"
		| string;
	ffmpeg_path: string;
	hardware_device?: string;
}

export interface UpscalingConfig {
	mode: "off" | "standard" | "auto" | "ai" | string;
	model:
		| "fsrcnnx-8"
		| "fsrcnnx-16"
		| "anime4k-cnn-m"
		| "anime4k-cnn-l"
		| "artcnn-c4f16"
		| "artcnn-c4f16-ds"
		| "artcnn-c4f32"
		| string;
}

export interface UpscalingCompatibilityOption {
	id: string;
	label: string;
	available: boolean;
	status: string;
	details?: string;
	method?: string;
}

export interface UpscalingCompatibilityDetection {
	ffmpeg_path: string;
	ffmpeg_available: boolean;
	current_mode: string;
	current_model: string;
	recommended_mode: "off" | "standard" | "auto" | "ai" | string;
	recommended_model?: string;
	standard: UpscalingCompatibilityOption;
	models: UpscalingCompatibilityOption[];
	notes?: string[];
}

export interface HDREnhancementConfig {
	enabled: boolean | null;
	strength: "conservative" | "balanced" | "vivid" | string;
}

export interface HDREnhancementCompatibilityDetection {
	ffmpeg_path: string;
	ffmpeg_available: boolean;
	available: boolean;
	current_enabled: boolean;
	current_strength: string;
	status: string;
	details?: string;
	notes?: string[];
}

export interface LibraryOptimizerConfig {
	enabled: boolean;
	automatic: boolean;
	target_codec: "hevc" | "av1" | string;
	quality: "high" | "balanced" | "small" | string;
	audio_policy: "best_english" | "all_english" | "all" | string;
	audio_format: "copy" | "eac3" | "aac" | string;
	subtitle_policy: "forced_english" | "english" | "remove" | "all" | string;
	pause_during_playback: boolean;
	skip_dolby_vision: boolean;
	minimum_savings_percent: number;
	quarantine_days: number;
}

export interface LibraryOptimizerEncoderCapability {
	codec: string;
	label: string;
	encoder: string;
	hardware: string;
	available: boolean;
	status: string;
	details?: string;
}

export interface LibraryOptimizerCapabilities {
	ffmpeg_path: string;
	ffmpeg_available: boolean;
	ffprobe_available: boolean;
	recommended_hardware: string;
	recommended_hevc?: string;
	recommended_av1?: string;
	hevc: LibraryOptimizerEncoderCapability[];
	av1: LibraryOptimizerEncoderCapability[];
	audio_copy: boolean;
	eac3: boolean;
	aac: boolean;
	library_writable: boolean;
	writable_libraries: number;
	total_libraries: number;
	hdr_preservation: boolean;
	dolby_vision_hdr10: boolean;
	dolby_vision_policy: string;
	notes?: string[];
}

export interface LibraryOptimizerAnalysis {
	generated_at: string;
	total_files: number;
	eligible_files: number;
	video_conversions: number;
	track_cleanup_only: number;
	previously_handled: number;
	previously_failed: number;
	dolby_vision_skipped: number;
	dolby_vision_hdr10: number;
	media_details_missing: number;
	unavailable_files: number;
	source_bytes: number;
	eligible_bytes: number;
	codecs: Record<string, number>;
}

export interface LibraryOptimizerStatus {
	state: string;
	message?: string;
	running: boolean;
	paused: boolean;
	waiting_for_playback: boolean;
	waiting_for_media_markers: boolean;
	started_at?: string;
	finished_at?: string;
	current_file?: string;
	current: number;
	total: number;
	completed: number;
	skipped: number;
	failed: number;
	original_bytes: number;
	output_bytes: number;
	saved_bytes: number;
	last_error?: string;
	analysis?: LibraryOptimizerAnalysis;
}

export interface MediaMarkersConfig {
	enabled: boolean;
	pause_during_playback: boolean;
}

export interface SeekPreviewsConfig {
	enabled: boolean;
}

export interface SeekPreviewStatus {
	enabled: boolean;
	running: boolean;
	state: string;
	message: string;
	current_file?: string;
	total: number;
	checked: number;
	created: number;
	reused: number;
	failed: number;
	last_error?: string;
}

export interface MediaMarkerStatus {
	enabled: boolean;
	running: boolean;
	waiting_for_playback: boolean;
	waiting_for_library_optimizer: boolean;
	state: "idle" | "scanning" | "waiting" | "warning" | "error" | "disabled" | string;
	message?: string;
	started_at?: string;
	finished_at?: string;
	current_file?: string;
	library_videos: number;
	completed: number;
	queued: number;
	checked: number;
	created: number;
	reused: number;
	failed: number;
	commercial_breaks: number;
	credits: number;
	errors?: string[];
}

export interface LibraryOptimizerHistoryRecord {
	path: string;
	status: "completed" | "skipped" | "failed" | string;
	action: string;
	source_codec?: string;
	target_codec?: string;
	original_bytes?: number;
	output_bytes?: number;
	saved_bytes?: number;
	message?: string;
	updated_at: string;
}

export interface LibraryOptimizerHistorySummary {
	total: number;
	completed: number;
	skipped: number;
	failed: number;
	original_bytes: number;
	output_bytes: number;
	saved_bytes: number;
}

export interface LibraryOptimizerLifetimeStats {
	completed_files: number;
	original_bytes: number;
	output_bytes: number;
	saved_bytes: number;
}

export interface LibraryOptimizerHistory {
	summary: LibraryOptimizerHistorySummary;
	lifetime: LibraryOptimizerLifetimeStats;
	filtered_total: number;
	offset: number;
	limit: number;
	records: LibraryOptimizerHistoryRecord[];
}

export interface TranscodingHardwareOption {
	id: string;
	label: string;
	available: boolean;
	device?: string;
	status: string;
	details?: string;
}

export interface TranscodingHardwareStatus {
	ffmpeg_path: string;
	ffmpeg_available: boolean;
	current: string;
	current_device?: string;
}

export interface TranscodingHardwareDetection extends TranscodingHardwareStatus {
	recommended: string;
	recommended_device?: string;
	options: TranscodingHardwareOption[];
	notes?: string[];
}

// Segment cache configuration
export interface SegmentCacheConfig {
	enabled: boolean | null;
	cache_path: string;
	max_size_gb: number;
	expiry_hours: number;
}

// Health configuration
export interface HealthConfig {
	enabled?: boolean;
	library_dir?: string;
	cleanup_orphaned_metadata?: boolean;
	check_interval_seconds?: number;
	max_connections_for_health_checks?: number;
	check_batch_size?: number; // Files fetched and swept together per health-check cycle
	max_concurrent_jobs?: number; // Max concurrent health check jobs
	segment_sample_percentage?: number; // Percentage of segments to check (1-100)
	max_retries?: number; // Max health check retries
	library_sync_interval_minutes?: number; // Library sync interval in minutes (optional)
	library_sync_concurrency?: number;
	check_all_segments?: boolean; // Whether to check all segments or use sampling
	resolve_repair_on_import?: boolean; // Automatically resolve pending repairs in the same directory when a new file is imported
	verify_data?: boolean; // Verify 1 byte of data for each segment
	read_timeout_seconds?: number; // Timeout for data verification
	acceptable_missing_segments_percentage?: number;
	repair: RepairConfig;
	// What happens when the health checker or a streaming read confirms real
	// (non-degraded) corruption: "repair" (default) triggers an Arr rescan;
	// "delete" removes the file and cleans up now-empty parent directories instead.
	corruption_action?: "repair" | "delete";
}

export interface RepairConfig {
	enabled: boolean;
	interval_minutes: number;
	max_cooldown_hours: number;
	max_repair_retries: number; // Max repair notification retries
	exponential_backoff: boolean;
}

// Dry run result for library sync
export interface DryRunSyncResult {
	orphaned_metadata_count: number; // Number of orphaned metadata files
	orphaned_library_files: number; // Number of orphaned library files (symlinks/STRM)
	database_records_to_clean: number; // Number of database records to clean
	would_cleanup: boolean; // Whether cleanup would occur based on config
}

// Import strategy type
export type ImportStrategy = "NONE" | "SYMLINK" | "STRM";

// Import configuration
export interface ImportConfig {
	max_processor_workers: number;
	queue_processing_interval_seconds: number; // Interval in seconds for queue processing
	allowed_file_extensions: string[];
	max_download_prefetch: number;
	segment_sample_percentage: number; // Percentage of segments to check (1-100)
	read_timeout_seconds: number;
	import_strategy: ImportStrategy;
	import_dir?: string | null;
	watch_dir?: string | null;
	watch_interval_seconds?: number | null;
	allow_nested_rar_extraction?: boolean;
	rename_to_nzb_name?: boolean;
	filter_sample_files?: boolean;
	failed_item_retention_hours?: number | null;
	history_retention_days?: number | null;
}

// Log configuration
export interface LogConfig {
	file: string;
	level: string;
	max_size: number;
	max_age: number;
	max_backups: number;
	compress: boolean;
}

// NNTP Provider configuration (sanitized)
export interface ProviderConfig {
	id: string;
	name?: string;
	host: string;
	port: number;
	username: string;
	max_connections: number;
	inflight_requests: number;
	stat_inflight_requests: number;
	tls: boolean;
	insecure_tls: boolean;
	proxy_url?: string;
	password_set: boolean;
	enabled: boolean;
	is_backup_provider: boolean;
	skip_ping?: boolean;
	keepalive_interval_seconds?: number;
	keepalive_command?: string;
	user_agent?: string;
	quota_bytes?: number;
	quota_period_hours?: number;
	last_rtt_ms?: number;
	last_speed_test_mbps?: number;
	last_speed_test_time?: string;
	account_expiration_date?: string;
}

// Pipeline auto-tune result for a single provider
export interface PipelineDepthSample {
	depth: number;
	mbps: number;
}

export interface PipelineTuneResponse {
	recommended_inflight: number;
	baseline_mbps: number;
	best_mbps: number;
	improvement_pct: number;
	enabled: boolean;
	test_connections: number;
	tested: PipelineDepthSample[];
	warning?: string;
}

// SABnzbd configuration
export interface SABnzbdConfig {
	enabled: boolean;
	complete_dir: string;
	download_client_base_url?: string;
	categories: SABnzbdCategory[];
	history_retention_minutes: number;
	fallback_host?: string;
	fallback_api_key?: string; // Obfuscated when returned from API
	fallback_api_key_set?: boolean; // For display purposes only
}

// SABnzbd category configuration
export interface SABnzbdCategory {
	name: string;
	order: number;
	priority: number;
	dir: string;
}

// Configuration update request types
export interface ConfigUpdateRequest {
	server?: ServerUpdateRequest;
	api?: APIUpdateRequest;
	auth?: AuthUpdateRequest;
	database?: DatabaseUpdateRequest;
	metadata?: MetadataUpdateRequest;
	streaming?: StreamingUpdateRequest;
	transcoding?: Partial<TranscodingConfig>;
	upscaling?: Partial<UpscalingConfig>;
	hdr_enhancement?: Partial<HDREnhancementConfig>;
	library_optimizer?: Partial<LibraryOptimizerConfig>;
	media_markers?: Partial<MediaMarkersConfig>;
	seek_previews?: Partial<SeekPreviewsConfig>;
	segment_cache?: Partial<SegmentCacheConfig>;
	health?: HealthUpdateRequest;
	import?: ImportUpdateRequest;
	log?: LogUpdateRequest;
	sabnzbd?: SABnzbdUpdateRequest;
	arrs?: ArrsConfig;
	stremio?: Partial<StremioConfig>;
	newznab?: Partial<NewznabConfig>;
	local_media?: Partial<LocalMediaConfig>;
	tube_tv?: Partial<TubeTVConfig>;
	over_the_air?: Partial<OverTheAirConfig>;
	tater_bumpers?: Partial<TaterBumpersConfig>;
	providers?: ProviderUpdateRequest[];
	profiler_enabled?: boolean;
}

export interface OverTheAirConfig {
	hdhomerun_address: string;
}

// Server update request
export interface ServerUpdateRequest {
	port?: number;
	host?: string;
}

// API update request
export interface APIUpdateRequest {
	prefix?: string;
}

// Auth update request
export interface AuthUpdateRequest {
	login_required?: boolean;
}

// Database update request
export interface DatabaseUpdateRequest {
	type?: string;
	path?: string;
	dsn?: string;
}

// Metadata update request
export interface MetadataUpdateRequest {
	root_path?: string;
	delete_source_nzb_on_removal?: boolean;
	backup?: MetadataBackupConfig;
}

// Streaming update request
export interface StreamingUpdateRequest {
	max_prefetch?: number;
	failure_masking?: Partial<FailureMaskingConfig>;
}

// Health update request
export interface HealthUpdateRequest {
	enabled?: boolean;
	library_dir?: string;
	cleanup_orphaned_metadata?: boolean;
	check_interval_seconds?: number; // Interval in seconds (optional)
	max_connections_for_health_checks?: number;
	check_batch_size?: number; // Files fetched and swept together per health-check cycle
	max_concurrent_jobs?: number; // Max concurrent health check jobs
	segment_sample_percentage?: number; // Percentage of segments to check (1-100)
	max_retries?: number;
	read_timeout_seconds?: number;
	library_sync_interval_minutes?: number; // Library sync interval in minutes (optional)
	library_sync_concurrency?: number;
	check_all_segments?: boolean; // Whether to check all segments or use sampling
	resolve_repair_on_import?: boolean;
	verify_data?: boolean;
	acceptable_missing_segments_percentage?: number;
	repair?: Partial<RepairConfig>;
	corruption_action?: "repair" | "delete";
}

// Import update request
export interface ImportUpdateRequest {
	max_processor_workers?: number;
	queue_processing_interval_seconds?: number; // Interval in seconds for queue processing
	allowed_file_extensions?: string[];
	import_strategy?: ImportStrategy;
	import_dir?: string | null;
	watch_dir?: string | null;
	watch_interval_seconds?: number | null;
	allow_nested_rar_extraction?: boolean;
	rename_to_nzb_name?: boolean;
	filter_sample_files?: boolean;
}

// Log update request
export interface LogUpdateRequest {
	file?: string;
	level?: string;
	max_size?: number;
	max_age?: number;
	max_backups?: number;
	compress?: boolean;
}

// Provider update request
export interface ProviderUpdateRequest {
	name?: string;
	host?: string;
	port?: number;
	username?: string;
	password?: string;
	max_connections?: number;
	inflight_requests?: number;
	stat_inflight_requests?: number;
	tls?: boolean;
	insecure_tls?: boolean;
	proxy_url?: string;
	enabled?: boolean;
	is_backup_provider?: boolean;
	skip_ping?: boolean;
	keepalive_interval_seconds?: number;
	keepalive_command?: string;
	user_agent?: string;
	quota_bytes?: number;
	quota_period_hours?: number;
	account_expiration_date?: string;
}

// SABnzbd update request
export interface SABnzbdUpdateRequest {
	enabled?: boolean;
	complete_dir?: string;
	categories?: SABnzbdCategory[];
	history_retention_minutes?: number;
	fallback_host?: string;
	fallback_api_key?: string;
}

// Configuration section names for PATCH requests
export type ConfigSection =
	| "server"
	| "auth"
	| "metadata"
	| "streaming"
	| "transcoding"
	| "upscaling"
	| "hdr_enhancement"
	| "library_optimizer"
	| "media_markers"
	| "seek_previews"
	| "segment_cache"
	| "health"
	| "import"
	| "providers"
	| "sabnzbd"
	| "arrs"
	| "stremio"
	| "newznab"
	| "game_library"
	| "taterpak"
	| "public_access"
	| "local_media"
	| "tube_tv"
	| "over_the_air"
	| "tater_bumpers"
	| "players"
	| "tater"
	| "processing_nodes"
	| "system";

export interface ProviderFormData {
	name: string;
	host: string;
	port: number;
	username: string;
	password: string;
	max_connections: number;
	inflight_requests: number;
	stat_inflight_requests: number;
	tls: boolean;
	insecure_tls: boolean;
	proxy_url: string;
	enabled: boolean;
	is_backup_provider: boolean;
	skip_ping: boolean;
	keepalive_interval_seconds: number;
	keepalive_command: string;
	user_agent: string;
	quota_bytes: number;
	quota_period_hours: number;
	account_expiration_date: string;
}

export interface LogFormData {
	file: string;
	level: string;
	max_size: number;
	max_age: number;
	max_backups: number;
	compress: boolean;
}

// Arrs configuration types
export type ArrsType = "radarr" | "sonarr" | "lidarr" | "readarr" | "whisparr" | "sportarr";

export interface ArrsInstanceConfig {
	name: string;
	url: string;
	api_key: string;
	category?: string;
	enabled: boolean;
	sync_interval_hours: number;
}

export interface ArrsConfig {
	enabled: boolean;
	max_workers: number;
	webhook_base_url?: string;
	radarr_instances: ArrsInstanceConfig[];
	sonarr_instances: ArrsInstanceConfig[];
	lidarr_instances: ArrsInstanceConfig[];
	readarr_instances: ArrsInstanceConfig[];
	whisparr_instances: ArrsInstanceConfig[];
	sportarr_instances: ArrsInstanceConfig[];
	queue_cleanup_enabled?: boolean;
	queue_cleanup_interval_seconds?: number;
	queue_cleanup_grace_period_minutes?: number;
	queue_cleanup_max_failures?: number;
	queue_cleanup_rules?: StuckCleanupRule[];
}

export type StuckCleanupAction = "remove" | "blocklist" | "blocklist_search";

export interface StuckCleanupRule {
	message: string;
	enabled: boolean;
	action: StuckCleanupAction;
}

// Prowlarr indexer configuration (nested inside StremioConfig)
export interface ProwlarrConfig {
	enabled: boolean;
	host: string;
	api_key: string;
	categories: number[];
	languages: string[];
	qualities: string[];
}

// Stremio integration configuration
export interface StremioConfig {
	enabled: boolean;
	nzb_ttl_hours: number;
	base_url?: string;
	prowlarr: ProwlarrConfig;
}

// Newznab catalog configuration used by Tater Tube players.
export interface NewznabConfig {
	enabled: boolean;
	url: string;
	api_key: string;
	api_key_set?: boolean;
	username?: string;
	browse_limit: number;
	watch_again_limit: number;
	watch_again_retention_days: number;
}

export interface LocalMediaCategory {
	id: string;
	name: string;
	library_type?: LocalMediaLibraryType | string;
	paths: string[];
	enabled?: boolean;
	processing?: { optimization: boolean; markers: boolean; seek_previews: boolean };
}

export interface LocalMediaConfig {
	enabled: boolean;
	realtime_monitoring_enabled?: boolean;
	auto_scan_enabled?: boolean;
	auto_scan_interval_minutes?: number;
	audiodb_enabled?: boolean;
	audiodb_api_key?: string;
	audiodb_api_key_set?: boolean;
	tmdb_enabled?: boolean;
	tmdb_api_key?: string;
	tmdb_api_key_set?: boolean;
	categories: LocalMediaCategory[];
}

export type LocalMediaLibraryType = "movies" | "tv" | "music" | "folders";

export interface LocalMediaLibraryStats {
	files: number;
	movies: number;
	shows: number;
	episodes: number;
	artists: number;
	albums: number;
	songs: number;
	artwork: number;
	missing_artwork: number;
	metadata: number;
	missing_metadata: number;
	errors: number;
	size_bytes: number;
}

export interface LocalMediaIndexedCategory {
	id: string;
	name: string;
	library_type: LocalMediaLibraryType | string;
	paths: string[];
	enabled: boolean;
	stats: LocalMediaLibraryStats;
	errors?: string[];
}

export interface LocalMediaMusicAlbum {
	id: string;
	category_id: string;
	category_name: string;
	source_index: number;
	path: string;
	title: string;
	artist: string;
	album_artist?: string;
	genres?: string[];
	year?: string;
	track_count: number;
	disc_count: number;
	size_bytes: number;
	modified_unix: number;
	has_artwork: boolean;
	artwork_source?: "embedded" | "local" | "scraped" | "manual" | string;
	artwork_url?: string;
	artwork_locked: boolean;
	musicbrainz_id?: string;
	musicbrainz_artist_id?: string;
	artwork_updated?: number;
	artwork_storage?: "library" | "cache" | string;
	metadata_available: boolean;
	has_metadata: boolean;
	metadata_source?: "nfo" | string;
	nfo_ref?: string;
	artist_metadata_available: boolean;
	has_artist_metadata: boolean;
	artist_nfo_ref?: string;
	description?: string;
	styles?: string[];
}

export interface LocalMediaVideo {
	id: string;
	category_id: string;
	category_name: string;
	library_type: "movies" | "tv" | string;
	media_type: "movie" | "show" | string;
	source_index: number;
	path: string;
	title: string;
	year?: string;
	size_bytes: number;
	modified_unix: number;
	has_artwork: boolean;
	artwork_source?: "local" | "scraped" | "manual" | string;
	artwork_url?: string;
	artwork_locked: boolean;
	tmdb_id?: number;
	imdb_id?: string;
	tvdb_id?: number;
	artwork_updated?: number;
	has_metadata: boolean;
	metadata_source?: "nfo" | "scraped" | string;
	nfo_ref?: string;
	description?: string;
	tagline?: string;
	content_rating?: string;
	community_rating?: number;
	genres?: string[];
	actors?: string[];
}

export interface LocalMediaScanStatus {
	running: boolean;
	phase: "" | "discovering" | "scanning" | "durations" | "artwork" | "complete" | "error" | string;
	message?: string;
	started_at?: string;
	finished_at?: string;
	progress_current: number;
	progress_total: number;
	progress_percent: number;
	files_scanned: number;
	files_total: number;
	albums_processed: number;
	albums_total: number;
	videos_processed: number;
	videos_total: number;
	artwork_found: number;
	metadata_found: number;
	genre_matches: number;
	genre_unmatched: number;
	markers_processed: number;
	markers_total: number;
	marker_sidecars: number;
	marker_sidecars_reused: number;
	marker_files_failed: number;
	commercial_breaks_found: number;
	credits_found: number;
	marker_errors?: string[];
	error?: string;
	monitor?: LocalMediaMonitorStatus;
}

export interface LocalMediaMonitorPathStatus {
	category_id: string;
	category_name: string;
	path: string;
	state: "watching" | "periodic_only" | "unavailable" | "disabled" | string;
	message?: string;
}

export interface LocalMediaMonitorStatus {
	enabled: boolean;
	active: boolean;
	state: "watching" | "periodic_only" | "unavailable" | "disabled" | string;
	message?: string;
	watched_directories: number;
	paths: LocalMediaMonitorPathStatus[] | null;
	last_event_at?: string;
	last_scan_requested_at?: string;
}

export interface LocalMediaLibraryResponse {
	generated_at?: string;
	stale: boolean;
	categories: LocalMediaIndexedCategory[];
	stats: LocalMediaLibraryStats;
	albums: LocalMediaMusicAlbum[];
	total_albums: number;
	videos: LocalMediaVideo[];
	total_videos: number;
	offset: number;
	limit: number;
	scan: LocalMediaScanStatus;
}

export interface TubeTVCustomSource {
	category_id: string;
	source_index: number;
	path: string;
	title?: string;
	media_type?: string;
}

export interface TubeTVCustomChannel {
	id: string;
	title: string;
	channel_number?: string;
	commercials_enabled?: boolean;
	commercial_category?: string;
	bumpers_enabled?: boolean;
	bumper_groups?: string[];
	logo_path?: string;
	logo_title?: string;
	logo_position?: "top_left" | "top_right" | "bottom_right" | "bottom_left" | string;
	sources: TubeTVCustomSource[];
}

export interface TubeTVConfig {
	enabled: boolean;
	auto_channels: boolean;
	commercials_enabled: boolean;
	midroll_commercials: boolean;
	channel_logos_enabled: boolean;
	auto_channel_logo_overlay_enabled: boolean;
	auto_channel_logo_position: "top_left" | "top_right" | "bottom_right" | "bottom_left" | string;
	commercial_categories: string[];
	custom_channels: TubeTVCustomChannel[];
}

export interface TaterBumpersConfig {
	live_tv: boolean;
	local_movies: boolean;
	local_series: boolean;
	nzb_movies: boolean;
}

export interface TubeTVLogoResult {
	path: string;
	title: string;
	url: string;
	size?: number;
}

export interface TubeTVLogoSearchResponse {
	logos: TubeTVLogoResult[];
}

export interface TubeTVCommercialVideo {
	title: string;
	categoryId: string;
	category: string;
	name: string;
	url?: string;
	kind: string;
	local: boolean;
	duration: number;
	fullDuration: number;
}

export interface TubeTVCommercialCategory {
	id: string;
	title: string;
	count: number;
	videos: TubeTVCommercialVideo[];
}

export interface TubeTVCommercialLibrary {
	root: string;
	categories: TubeTVCommercialCategory[];
}

export type TubeTVBumperPlacement = "before" | "after" | "both";

export interface TubeTVBumperVideo {
	title: string;
	groupId: string;
	group: string;
	placement: TubeTVBumperPlacement;
	placementLabel: string;
	name: string;
	url?: string;
	kind: string;
	local: boolean;
	duration: number;
	fullDuration: number;
}

export interface TubeTVBumperGroup {
	id: string;
	title: string;
	placement: TubeTVBumperPlacement;
	placementLabel: string;
	count: number;
	videos: TubeTVBumperVideo[];
}

export interface TubeTVBumperLibrary {
	root: string;
	groups: TubeTVBumperGroup[];
}

export interface TaterBumperVideo {
	title: string;
	name: string;
	duration: number;
	fullDuration: number;
	size?: number;
}

export interface TaterBumperLibrary {
	root: string;
	mode: "built_in" | "custom";
	customActive: boolean;
	builtInCount: number;
	customCount: number;
	videos: TaterBumperVideo[];
}

export interface TubeTVLocalLibraryRow {
	id?: string;
	title: string;
	detail?: string;
	type?: string;
	mediaType?: string;
	categoryId?: string;
	sourceIndex: number;
	path?: string;
	count?: number;
	selectable: boolean;
	browsable: boolean;
}

export interface TubeTVLocalLibraryResponse {
	title: string;
	categoryId?: string;
	sourceIndex: number;
	path?: string;
	source?: TubeTVCustomSource;
	rows: TubeTVLocalLibraryRow[];
}

export interface TubeTVGuideScheduleItem {
	title?: string;
	kind?: string;
	type?: string;
	mediaType?: string;
	category?: string;
	categoryId?: string;
	group?: string;
	groupId?: string;
	placement?: TubeTVBumperPlacement;
	placementLabel?: string;
	path?: string;
	start?: number;
	end?: number;
	duration?: number;
	fullDuration?: number;
	mediaOffset?: number;
	durationKnown?: boolean;
	forceAdvance?: boolean;
	local?: boolean;
}

export interface TubeTVGuideChannel {
	number: string;
	title: string;
	streamUrl?: string;
	logoPath?: string;
	logoTitle?: string;
	logoPosition?: string;
	totalDuration: number;
	schedule: TubeTVGuideScheduleItem[];
}

export interface TubeTVGuideResponse {
	channels: TubeTVGuideChannel[];
	startedAt?: string;
	generatedAt?: string;
	updatedAt?: string;
	plannedUntil?: string;
	horizonHours: number;
	refillThresholdHours: number;
}

export interface TaterPlayer {
	id: string;
	name: string;
	created_at: string;
	last_seen_at?: string;
	app?: string;
	revoked_at?: string;
	linked_display_id?: string;
}

export interface TaterCompanionDisplay {
	id: string;
	name: string;
	room?: string;
	board?: string;
	firmware_version?: string;
	protocol_version: number;
	endpoint?: string;
	online: boolean;
	compatible: boolean;
	linked_player_id?: string;
	last_seen_at: string;
}

export interface TaterPairingCode {
	id: string;
	name?: string;
	code?: string;
	created_at: string;
	expires_at: string;
}

export interface TaterPlayersConfig {
	players: TaterPlayer[];
	pairing_codes: TaterPairingCode[];
	displays?: TaterCompanionDisplay[];
}

export interface TaterPairingCodeCreateResponse extends TaterPairingCode {
	code: string;
}

export interface TaterCoreConnection {
	id: string;
	name: string;
	assistant_name: string;
	created_at: string;
	last_seen_at?: string;
	revoked_at?: string;
}

export interface TaterViewingEvent {
	event_id: string;
	profile_id: string;
	player_id: string;
	source: string;
	media_id: string;
	media_type: string;
	title: string;
	series_title?: string;
	season?: number;
	episode?: number;
	position_ms: number;
	duration_ms: number;
	state: string;
	occurred_at: string;
}

export interface TaterRecommendationBatch {
	id: string;
	profile_id: string;
	core_id: string;
	assistant_name: string;
	summary: string;
	generated_at: string;
	expires_at: string;
}

export interface TaterRecommendation {
	id: string;
	rank: number;
	title: string;
	media_type: string;
	source: string;
	reason: string;
	feedback?: string;
}

export interface TaterAdminState {
	connections: TaterCoreConnection[];
	pairing_codes: TaterPairingCode[];
	viewing_events: TaterViewingEvent[];
	recommendation_batches: TaterRecommendationBatch[];
	active_recommendations: {
		batch?: TaterRecommendationBatch;
		items: TaterRecommendation[];
	};
}

// Helper type for configuration sections
interface ConfigSectionInfo {
	title: string;
	description: string;
	icon: string;
	canEdit: boolean;
	hidden?: boolean;
}

// Configuration sections metadata
// Provider management types
export interface ProviderTestRequest {
	provider_id?: string;
	host: string;
	port: number;
	username: string;
	password: string;
	tls: boolean;
	insecure_tls: boolean;
	proxy_url?: string;
	skip_ping?: boolean;
}

export interface ProviderTestResponse {
	success: boolean;
	error_message?: string;
	rtt_ms?: number;
}

export interface ProviderCreateRequest {
	name?: string;
	host: string;
	port: number;
	username: string;
	password: string;
	max_connections: number;
	inflight_requests?: number;
	stat_inflight_requests?: number;
	tls: boolean;
	insecure_tls: boolean;
	proxy_url?: string;
	enabled: boolean;
	is_backup_provider: boolean;
	skip_ping?: boolean;
	keepalive_interval_seconds?: number;
	keepalive_command?: string;
	user_agent?: string;
	quota_bytes?: number;
	quota_period_hours?: number;
	account_expiration_date?: string;
}

export interface ProviderReorderRequest {
	provider_ids: string[];
}

export const CONFIG_SECTIONS: Record<ConfigSection | "system", ConfigSectionInfo> = {
	server: {
		title: "Server",
		description: "Configure the web UI and API host/port.",
		icon: "Globe",
		canEdit: true,
		hidden: true,
	},
	auth: {
		title: "Authentication",
		description: "User authentication and login settings",
		icon: "Shield",
		canEdit: true,
	},
	metadata: {
		title: "Stream Metadata",
		description: "Configure where processed NZB metadata and streamer cache state are stored.",
		icon: "Folder",
		canEdit: true,
	},
	streaming: {
		title: "Streaming",
		description: "Segment prefetch and on-disk cache settings for smoother media playback.",
		icon: "Download",
		canEdit: true,
	},
	transcoding: {
		title: "Hardware Transcoding",
		description:
			"FFmpeg playback conversion profiles and hardware acceleration for Stream and Local media.",
		icon: "Cpu",
		canEdit: true,
	},
	upscaling: {
		title: "Upscaling",
		description:
			"Choose how lower-resolution video is enlarged when a Tater Tube TV display has a higher resolution.",
		icon: "Sparkles",
		canEdit: true,
	},
	hdr_enhancement: {
		title: "HDR Enhancement",
		description:
			"Optionally enhance SDR on-demand video into HDR10 for compatible Tater Tube TV displays.",
		icon: "Sun",
		canEdit: true,
	},
	library_optimizer: {
		title: "Library Optimization",
		description:
			"Safely reduce local-library storage with HEVC or AV1, curated audio, and subtitle cleanup.",
		icon: "HardDrive",
		canEdit: true,
	},
	media_markers: {
		title: "Breaks & Credits",
		description:
			"Automatically detect natural commercial transitions and ending credits in local video.",
		icon: "ScanSearch",
		canEdit: true,
	},
	seek_previews: {
		title: "Seek Previews",
		description: "Create timeline thumbnails for movies and episodes in your local library.",
		icon: "Film",
		canEdit: true,
	},
	segment_cache: {
		title: "Segment Cache",
		description: "Segment-aligned disk cache for smoother media playback.",
		icon: "HardDrive",
		canEdit: true,
		hidden: true,
	},
	health: {
		title: "Health Monitoring",
		description: "File health monitoring and automatic repair settings",
		icon: "Shield",
		canEdit: true,
		hidden: true,
	},
	import: {
		title: "NZB Processing",
		description: "Configure workers that prepare NZB releases for streaming.",
		icon: "Cog",
		canEdit: true,
	},
	providers: {
		title: "NNTP Providers",
		description: "Usenet provider configuration used by the streaming engine.",
		icon: "Radio",
		canEdit: true,
	},
	sabnzbd: {
		title: "SABnzbd API",
		description:
			"Emulate a SABnzbd server to allow ARR applications to send NZBs to Tater Tube Server.",
		icon: "Download",
		canEdit: true,
		hidden: true,
	},
	arrs: {
		title: "Media Managers",
		description: "Connect Radarr and Sonarr for Library Cleanup replacement requests.",
		icon: "Cog",
		canEdit: true,
	},
	processing_nodes: {
		title: "Processing Nodes",
		description: "Pair and monitor standalone Tater Tube Processors.",
		icon: "Network",
		canEdit: true,
	},
	stremio: {
		title: "Stremio Integration",
		description: "Enable the Stremio addon and direct NZB stream endpoint.",
		icon: "Tv",
		canEdit: true,
		hidden: true,
	},
	newznab: {
		title: "Newznab Stream",
		description: "Configure the player-facing Stream catalog for Tater Tube.",
		icon: "Link",
		canEdit: true,
	},
	public_access: {
		title: "YouTube",
		description: "Share YouTube playlists with Tater Tube Retro.",
		icon: "ListVideo",
		canEdit: true,
	},
	game_library: {
		title: "Game Library",
		description: "Match ROM folders to systems for Game Center.",
		icon: "Gamepad2",
		canEdit: true,
	},
	taterpak: {
		title: "TaterPak",
		description: "Pack ROMs, manage backups and restore packed games.",
		icon: "Archive",
		canEdit: true,
	},
	local_media: {
		title: "Local Media",
		description: "Expose server-local folders as The Tube categories.",
		icon: "Folder",
		canEdit: true,
	},
	tube_tv: {
		title: "Tube TV",
		description: "Server-side The Tube channels, custom lineups, and commercial breaks.",
		icon: "Tv",
		canEdit: true,
	},
	over_the_air: {
		title: "Over The Air",
		description: "Share a single HDHomeRun with paired Retro players.",
		icon: "Radio",
		canEdit: true,
	},
	tater_bumpers: {
		title: "Tater Bumpers",
		description: "Choose where paired players may use the built-in Tater Tube bumpers.",
		icon: "Sparkles",
		canEdit: true,
	},
	players: {
		title: "Tater Tube Players",
		description: "Pair, view, and revoke Tater Tube player devices.",
		icon: "Tv",
		canEdit: true,
	},
	tater: {
		title: "Tater",
		description: "Connect Tater Core, review viewing context, and manage Tater's picks.",
		icon: "Sparkles",
		canEdit: true,
	},
	system: {
		title: "System",
		description: "System settings",
		icon: "HardDrive",
		canEdit: true,
	},
};

export interface FoilSettings {
	enabled: boolean;
	user: string;
	retro: boolean;
	welcomeMessage?: string;
}

export interface FoilStatus extends FoilSettings {
	welcomeMessage: string;
	host?: string;
	configured: boolean;
	ready: boolean;
	counts: Record<string, number>;
	path: string;
}

export interface GameShareSettings {
	enabled: boolean;
	share: string;
	user: string;
}

export interface GameShareStatus extends GameShareSettings {
	discoveryHost?: string;
	library?: boolean;
	uploads?: boolean;
	available: boolean;
	running: boolean;
	configured: boolean;
	folder: boolean;
	problem?: string;
}

export interface TaterPakSettings {
	deleteOriginals?: boolean;
	disabled?: boolean;
	directory?: string;
	memoryMiB?: number;
	diskGiB?: number;
	mode?: "32" | "64" | "fast";
}
export interface ManagedGame {
	region?: string;
	name: string;
	files: number;
	packed: boolean;
	eligible: boolean;
	converted?: boolean;
	id: string;
	title: string;
	original: number;
	stored: number;
	backup: boolean;
}
export interface SystemStorage {
	system: string;
	games: number;
	eligible: number;
	packed: number;
	original: number;
	compressed: number;
	backups: number;
	backupBytes: number;
	managed: number;
	lifetimeSaved: number;
	restores: number;
}
export interface GameSettings {
	taterpak?: TaterPakSettings;
	onlineCovers: boolean;
	saveCovers: boolean;
	root: string;
	bios: string;
	automatic: boolean;
	fullScanHours?: number;
	changeCheckMinutes?: number;
	mappings: Record<string, string> | null;
}
export interface GameDashboard {
	packingRevision: string;
	storage: SystemStorage[] | null;
	archives: number;
	taterpakAvailable: boolean;
	switchKeysReady: boolean;
	taterMount: boolean;
	cache: { memory: number; disk: number; entries: number };
	packing: {
		operation?: string;
		system?: string;
		running: boolean;
		refreshing?: boolean;
		canceled: boolean;
		current: string;
		progress?: {
			phase: "preparing" | "encoding" | "optimizing" | "verifying" | "saving";
			done: number;
			total: number;
			member?: number;
			members?: number;
		};
		failure: string;
		warning?: string;
		mode: string;
		total: number;
		packed: number;
		skipped: number;
		failed: number;
		sourceBytes: number;
		packedBytes: number;
	};
	covers?: {
		downloading: boolean;
		local: number;
		eligible: number;
		active: number;
		current: string;
		lastFound: string;
		found: number;
		missing: number;
		failed: number;
		error: string;
	};
	settings: GameSettings;
	running: boolean;
	checking: boolean;
	checked: string;
	saving: boolean;
	failure: string;
	scanned: string;
	games: number;
	biosCount: number;
	skipped: number;
	folders: { path: string; match: string; count: number }[] | null;
	systems: { id: string; label: string }[];
}
