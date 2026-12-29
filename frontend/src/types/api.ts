// Base API Response types
export interface APIResponse<T = unknown> {
	success: boolean;
	data?: T;
	error?:
		| string
		| {
				code: string;
				message: string;
				details: string;
		  };
	meta?: {
		playback_active?: boolean;
		count: number;
		limit: number;
		offset: number;
		total?: number;
	};
}

// Queue types
export const QueueStatus = {
	PENDING: "pending",
	PROCESSING: "processing",
	COMPLETED: "completed",
	FAILED: "failed",
} as const;

export type QueueStatus = (typeof QueueStatus)[keyof typeof QueueStatus];

export interface QueueItem {
	id: number;
	nzb_path: string;
	nzb_display_name: string;
	target_path: string;
	category?: string;
	relative_path?: string;
	priority: number;
	status: QueueStatus;
	created_at: string;
	updated_at: string;
	started_at?: string;
	completed_at?: string;
	retry_count: number;
	max_retries: number;
	error_message?: string;
	batch_id?: string;
	metadata?: string;
	file_size?: number;
	percentage?: number; // Progress percentage (0-100), only present for items being processed
	stage?: string; // Human-readable stage label (e.g. "Validating segments"), injected client-side from live progress
	storage_path?: string; // Prepared stream storage path populated after completion
	indexer?: string;
}

export interface ImportHistoryItem {
	id: number;
	nzb_name: string;
	file_name: string;
	virtual_path: string;
	library_path?: string;
	category?: string;
	metadata?: string;
	file_size: number;
	completed_at: string;
	indexer?: string;
}

export interface QueueStats {
	total_queued: number;
	total_processing: number;
	total_completed: number;
	total_failed: number;
	avg_processing_time_ms: number;
	last_updated: string;
}

export interface QueueHistoryRange {
	completed: number;
	failed: number;
	percentage: number;
}

export interface DailyStat {
	day: string;
	completed: number;
	failed: number;
}

export interface QueueHistoricalStatsResponse {
	last_24_hours: QueueHistoryRange;
	last_7_days: QueueHistoryRange;
	last_30_days: QueueHistoryRange;
	last_365_days: QueueHistoryRange;
	daily: DailyStat[];
}

// NZBLNK upload types
export interface NZBLnkResult {
	link: string;
	success: boolean;
	queue_id?: number;
	title?: string;
	error_message?: string;
}

export interface UploadNZBLnkResponse {
	results: NZBLnkResult[];
	success_count: number;
	failed_count: number;
}

// Manual Scan types
export const ScanStatus = {
	IDLE: "idle",
	SCANNING: "scanning",
	CANCELING: "canceling",
} as const;

export type ScanStatus = (typeof ScanStatus)[keyof typeof ScanStatus];

export interface ManualScanRequest {
	path: string;
}

export interface ScanStatusResponse {
	status: ScanStatus;
	path?: string;
	start_time?: string;
	files_found: number;
	files_added: number;
	current_file?: string;
	last_error?: string;
}

// Import Job types
export interface MigrationStats {
	pending: number;
	imported: number;
	failed: number;
	symlinks_migrated: number;
	total: number;
}

export interface ImportStatusResponse {
	status: "idle" | "running" | "canceling" | "completed";
	total: number;
	added: number;
	failed: number;
	skipped?: number;
	last_error?: string;
	migration_stats?: MigrationStats;
}

// Health types
export const HealthStatus = {
	PENDING: "pending",
	CHECKING: "checking",
	HEALTHY: "healthy",
	CORRUPTED: "corrupted",
	REPAIR_TRIGGERED: "repair_triggered",
	DEGRADED: "degraded",
} as const;

export type HealthStatus = (typeof HealthStatus)[keyof typeof HealthStatus];

export const HealthPriority = {
	Normal: 0,
	High: 1,
	Next: 2,
} as const;

export type HealthPriority = (typeof HealthPriority)[keyof typeof HealthPriority];

export interface FileHealth {
	id: number;
	file_path: string;
	status: HealthStatus;
	last_checked: string;
	last_error?: string;
	retry_count: number;
	max_retries: number;
	source_nzb_path?: string;
	library_path?: string;
	error_details?: string;
	repair_retry_count: number;
	max_repair_retries: number;
	created_at: string;
	updated_at: string;
	scheduled_check_at?: string;
	priority: HealthPriority;
	// Failure masking fields
	streaming_failure_count: number;
	is_masked: boolean;
	indexer?: string;
	metadata?: string;
}

export interface HealthStats {
	total: number;
	pending: number;
	healthy: number;
	corrupted: number;
	repair_triggered: number;
	checking: number;
	degraded: number;
}

export interface SystemInfo {
	version?: string;
	git_commit?: string;
	start_time: string;
	uptime: string;
	go_version?: string;
	os?: string;
	arch?: string;
	cpus?: number;
	hostname?: string;
	mem_alloc?: number;
	mem_sys?: number;
}

export interface SystemStatsResponse {
	queue: QueueStats;
	health: HealthStats;
	system: SystemInfo;
}

// Playback-impact classification embedded in FileHealth.error_details JSON.
// Produced by the hole model (internal/holes): "degraded" files are still
// playable (streaming zero-fills the missing segments), "failed" are not.
export type PlaybackImpactVerdict = "clean" | "degraded" | "failed" | "unknown";

export interface PlaybackImpact {
	verdict: PlaybackImpactVerdict;
	total_missing?: number;
	longest_run?: number;
	sampled?: number;
	total_segments?: number;
	padded_ratio?: number;
}

// Structured envelope stored in FileHealth.error_details. Legacy records may
// hold other JSON shapes or plain strings — always parse defensively.
export interface HealthErrorDetails {
	error_type?: string;
	message?: string;
	missing_articles?: number;
	total_articles?: number;
	sampled?: number;
	playback_impact?: PlaybackImpact;
}

export interface HealthCleanupRequest {
	older_than?: string;
	status?: HealthStatus;
	delete_files?: boolean;
}

export interface HealthCleanupResponse {
	records_deleted: number;
	files_deleted?: number;
	older_than: string;
	status_filter?: HealthStatus;
	file_deletion_errors?: string[];
	warning?: string;
}

// File metadata types
export interface SegmentInfo {
	message_id: string;
	segment_size: number;
	start_offset: number;
	end_offset: number;
	available: boolean;
}

export interface NestedSegmentInfo {
	message_id: string;
	segment_size: number;
	start_offset: number;
	end_offset: number;
}

export interface NestedSourceInfo {
	volume_index: number;
	inner_length: number;
	inner_volume_size: number;
	encrypted: boolean;
	segment_count: number;
	segments: NestedSegmentInfo[];
}

export interface FileMetadata {
	file_size: number;
	source_nzb_path: string;
	status: "healthy" | "corrupted" | "unspecified";
	segment_count: number;
	available_segments?: number;
	encryption: "none" | "rclone";
	created_at: string;
	modified_at: string;
	password_protected: boolean;
	segments: SegmentInfo[];
	nested_sources?: NestedSourceInfo[];
}

// Authentication types
export interface User {
	id: string;
	email?: string;
	name: string;
	avatar_url?: string;
	provider: string;
	api_key?: string;
	is_admin: boolean;
	last_login?: string;
}

export interface AuthResponse {
	user?: User;
	redirect_url?: string;
	message?: string;
}

export interface ChangeOwnPasswordRequest {
	current_password: string;
	new_password: string;
}

// Health Worker types
export interface HealthCheckRequest {
	file_path: string;
	source_nzb_path: string;
	priority?: HealthPriority;
}

export interface HealthWorkerStatus {
	status: string;
	total_runs_completed: number;
	total_files_checked: number;
	total_files_recovered: number;
	total_files_corrupted: number;
	current_run_files_checked: number;
	pending_manual_checks: number;
	error_count: number;
	current_run_start_time?: string;
	last_run_time?: string;
	next_run_time?: string;
	last_error?: string;
}

// Library Sync types
export interface LibrarySyncProgress {
	total_files: number;
	processed_files: number;
	start_time: string;
}

export interface LibrarySyncResult {
	files_added: number;
	files_deleted: number;
	duration: number;
	completed_at: string;
}

export interface LibrarySyncStatus {
	is_running: boolean;
	progress?: LibrarySyncProgress;
	last_sync_result?: LibrarySyncResult;
}

// Pool Metrics types
export interface ProviderStatus {
	id: string;
	name?: string;
	host: string;
	username: string;
	used_connections: number;
	available_connections: number;
	max_connections: number;
	state: string;
	error_count: number;
	last_connection_attempt: string;
	last_successful_connect: string;
	failure_reason: string;
	current_speed_bytes_per_sec: number;
	ping_ms: number;
	last_speed_test_mbps: number;
	last_speed_test_time?: string;
	missing_count: number;
	missing_rate_per_minute: number;
	missing_warning: boolean;
	byte_count: number;
	byte_count_24h: number;
	started_at: string;
	quota_bytes?: number;
	quota_used?: number;
	quota_reset_at?: string;
	quota_exceeded?: boolean;
}

export interface ActiveGame {
	session_id: string;
	player_id: string;
	player_name: string;
	title: string;
	system: string;
	system_label: string;
	artwork_id?: string;
	elapsed_seconds: number;
}

export interface ActiveStream {
	seek_preview?: string;
	media_title?: string;
	series_title?: string;
	poster?: string;
	id: string;
	file_path: string;
	started_at: string;
	last_activity?: string;
	source: string;
	game_id?: string;
	game_system?: string;
	played_seconds?: number;
	player_id?: string;
	user_name?: string;
	client_ip?: string;
	user_agent?: string;
	bytes_sent: number;
	bytes_downloaded: number;
	current_offset: number;
	bytes_per_second: number;
	download_speed: number;
	speed_avg: number;
	total_size: number;
	eta: number;
	status: string;
	total_connections: number;
	buffered_offset: number;
	buffered_seconds?: number;
	buffer_target_seconds?: number;
	buffer_underruns?: number;
	playback_position_seconds: number;
	playback_start_seconds?: number;
	media_duration_seconds?: number;
	watched_seconds: number;
	transcoded: boolean;
	transcode_profile?: string;
	transcode_name?: string;
	hardware_acceleration?: string;
	hardware_device?: string;
	video_codec?: string;
	video_mode?: "direct" | "transcode" | "none" | string;
	audio_mode?: "direct" | "transcode" | "none" | string;
	audio_codec?: string;
	audio_channels?: number;
	source_width?: number;
	source_height?: number;
	output_width?: number;
	output_height?: number;
	upscaling_requested?: "auto" | "ai" | "spline36" | string;
	upscaling_method?: "ai" | "spline36" | "spline" | string;
	upscaling_model?:
		| "fsrcnnx-8"
		| "fsrcnnx-16"
		| "anime4k-cnn-m"
		| "anime4k-cnn-l"
		| "artcnn-c4f16"
		| "artcnn-c4f16-ds"
		| "artcnn-c4f32"
		| string;
	upscaling_active?: boolean;
	hdr_enhancement?: "conservative" | "balanced" | "vivid" | string;
	hdr_enhancement_active?: boolean;
	source_video_range?: string;
	output_video_range?: string;
	tone_mapped?: boolean;
	hardware_active: boolean;
	is_active?: boolean;
	activity_age_seconds?: number;
}

export interface PoolMetrics {
	bytes_downloaded: number;
	bytes_downloaded_24h: number;
	bytes_uploaded: number;
	articles_downloaded: number;
	articles_posted: number;
	total_errors: number;
	provider_errors: Record<string, number>;
	provider_bytes: Record<string, number>;
	download_speed_bytes_per_sec: number;
	max_download_speed_bytes_per_sec: number;
	upload_speed_bytes_per_sec: number;
	timestamp: string;
	started_at: string;
	providers: ProviderStatus[];
	import_connection_capacity: number;
	import_connection_limit: number;
	import_connections_in_use: number;
	import_connections_queued: number;
	stream_reserved_connections: number;
	active_playback_streams: number;
}

// System Browse types
export interface FileEntry {
	name: string;
	path: string;
	is_dir: boolean;
	size: number;
	mod_time: string;
}

export interface SystemBrowseResponse {
	current_path: string;
	parent_path: string;
	files: FileEntry[];
}

export interface ProviderHistoricalStat {
	timestamp: string;
	provider_id: string;
	bytes_downloaded: number;
}

export interface ProviderHistoricalStatsResponse {
	stats: ProviderHistoricalStat[];
}

export interface ProviderSpeedTestHistoryStat {
	id: number;
	provider_id: string;
	speed_mbps: number;
	created_at: string;
}

export interface ProviderSpeedTestHistoryResponse {
	history: ProviderSpeedTestHistoryStat[];
}
