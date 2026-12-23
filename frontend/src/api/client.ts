import type {
	ActiveGame,
	ActiveStream,
	APIResponse,
	AuthResponse,
	ChangeOwnPasswordRequest,
	FileHealth,
	FileMetadata,
	HealthCheckRequest,
	HealthCleanupRequest,
	HealthCleanupResponse,
	HealthPriority,
	HealthStats,
	HealthWorkerStatus,
	ImportHistoryItem,
	LibrarySyncStatus,
	ManualScanRequest,
	PoolMetrics,
	ProviderHistoricalStatsResponse,
	ProviderSpeedTestHistoryResponse,
	QueueHistoricalStatsResponse,
	QueueItem,
	QueueStats,
	ScanStatusResponse,
	SystemBrowseResponse,
	SystemStatsResponse,
	UploadNZBLnkResponse,
	User,
} from "../types/api";
import type {
	ConfigResponse,
	ConfigSection,
	ConfigUpdateRequest,
	FoilSettings,
	FoilStatus,
	GameDashboard,
	GameSettings,
	GameShareSettings,
	GameShareStatus,
	HDREnhancementCompatibilityDetection,
	LibraryOptimizerAnalysis,
	LibraryOptimizerCapabilities,
	LibraryOptimizerHistory,
	LibraryOptimizerStatus,
	LocalMediaLibraryResponse,
	LocalMediaMusicAlbum,
	LocalMediaScanStatus,
	LocalMediaVideo,
	ManagedGame,
	MediaMarkerStatus,
	PipelineTuneResponse,
	ProviderConfig,
	ProviderCreateRequest,
	ProviderReorderRequest,
	ProviderTestRequest,
	ProviderTestResponse,
	ProviderUpdateRequest,
	SeekPreviewStatus,
	TaterAdminState,
	TaterBumperLibrary,
	TaterPairingCodeCreateResponse,
	TaterPlayersConfig,
	TranscodingHardwareDetection,
	TranscodingHardwareStatus,
	TubeTVBumperLibrary,
	TubeTVCommercialLibrary,
	TubeTVGuideResponse,
	TubeTVLocalLibraryResponse,
	TubeTVLogoSearchResponse,
	UpscalingCompatibilityDetection,
} from "../types/config";
import type {
	CleanupAction,
	CleanupFinding,
	CleanupResults,
	ProcessingNode,
	ProcessorLink,
	ProcessorPolicy,
	ProcessorReport,
	Workspace,
} from "../types/processing";
import type { PublicLibrary } from "../types/publicAccess";
import type { UpdateChannel, UpdateStatusResponse } from "../types/update";

export interface LogEntry {
	time: string;
	level: string;
	msg: string;
	attrs?: Record<string, unknown>;
	[key: string]: unknown;
}

export class APIError extends Error {
	public status: number;
	public details: string;

	constructor(status: number, message: string, details: string) {
		super(message);
		this.status = status;
		this.name = "APIError";
		this.details = details;
	}
}

/**
 * Shape of the JSON error envelope returned by the server. The `error` field
 * may be a structured object ({ message, details }) or a plain string, with
 * top-level `message`/`details` used as fallbacks.
 */
interface ApiErrorEnvelope {
	error?: { message?: string; details?: string } | string;
	message?: string;
	details?: string;
}

/**
 * Builds an APIError from a parsed error response body, applying the standard
 * fallback chain: nested error.message → top-level message → HTTP status text;
 * details similarly (nested error.details → top-level details → "").
 */
function extractApiError(status: number, statusText: string, body: ApiErrorEnvelope): APIError {
	const nestedError = typeof body.error === "object" ? body.error : undefined;
	const errorMessage =
		(typeof body.error === "object" ? nestedError?.message : body.error) ||
		body.message ||
		`HTTP ${status}: ${statusText}`;
	const errorDetails = nestedError?.details || body.details || "";

	return new APIError(status, errorMessage, errorDetails);
}

class APIClient {
	private baseURL: string;

	constructor(baseURL = "/api") {
		this.baseURL = baseURL;
	}

	getWorkspace() {
		return this.request<Workspace>("/workspace");
	}

	getProcessorOverview() {
		return this.request<ProcessorReport>("/processor/overview");
	}

	getProcessorPolicy() {
		return this.request<ProcessorPolicy>("/processor/policy");
	}

	saveProcessorPolicy(policy: Partial<ProcessorPolicy>) {
		return this.request<ProcessorPolicy>("/processor/policy", {
			method: "PATCH",
			body: JSON.stringify(policy),
		});
	}

	getProcessorLink() {
		return this.request<ProcessorLink>("/processor/link");
	}

	saveProcessorLink(link: { url: string; token: string; pause_during_playback: boolean }) {
		return this.request<{ linked: boolean }>("/processor/link", {
			method: "PUT",
			body: JSON.stringify(link),
		});
	}

	getProcessingNodes() {
		return this.request<ProcessingNode[]>("/processing-nodes");
	}

	createProcessingNode(name: string) {
		return this.request<{ id: string; token: string }>("/processing-nodes", {
			method: "POST",
			body: JSON.stringify({ name }),
		});
	}

	revokeProcessingNode(id: string) {
		return this.request<void>(`/processing-nodes/${encodeURIComponent(id)}`, { method: "DELETE" });
	}

	getLibraryCleanup(status = "review", search = "", offset = 0, limit = 30) {
		const params = new URLSearchParams({
			status,
			search,
			offset: String(offset),
			limit: String(limit),
		});
		return this.request<CleanupResults>(`/library-cleanup?${params}`);
	}

	matchCleanupFinding(id: string) {
		return this.request<{ manager: string; title: string; match_key: string }>(
			`/library-cleanup/${encodeURIComponent(id)}/match`,
			{
				method: "POST",
			},
		);
	}

	actOnCleanupFinding(id: string, action: CleanupAction, matchKey?: string) {
		return this.request<CleanupFinding>(`/library-cleanup/${encodeURIComponent(id)}/action`, {
			method: "POST",
			body: JSON.stringify({ action, confirmation: id, match_key: matchKey }),
		});
	}

	private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
		const url = `${this.baseURL}${endpoint}`;

		const config: RequestInit = {
			credentials: "include", // Include cookies for Safari compatibility
			cache: "no-store",
			headers: {
				"Content-Type": "application/json",
				...options.headers,
			},
			...options,
		};

		try {
			const response = await fetch(url, config);

			// Auth proxy (e.g. Authelia) issues a 302 to the login page. With
			// redirect: "manual" in the service worker the SW returns an opaque
			// redirect here instead of following it cross-origin (which would
			// CORS-fail). Reload so the browser navigates through Authelia.
			if (response.type === "opaqueredirect") {
				window.location.reload();
				throw new APIError(302, "Session expired, redirecting to login", "");
			}

			if (!response.ok) {
				if (response.status === 401) {
					window.dispatchEvent(new CustomEvent("api:unauthorized"));
				}
				let errorData: ApiErrorEnvelope = {};
				try {
					errorData = await response.json();
				} catch {
					// empty or non-JSON error body — fall through to status-based message
				}

				throw extractApiError(response.status, response.statusText, errorData);
			}

			const data: APIResponse<T> = await response.json();

			if (!data.success) {
				// Handle error in the success=false format
				const errorMessage =
					(typeof data.error === "object" ? data.error?.message : data.error) ||
					"API request failed";
				const errorDetails = typeof data.error === "object" ? data.error?.details || "" : "";
				throw new APIError(response.status, errorMessage, errorDetails);
			}

			return data.data as T;
		} catch (error) {
			if (error instanceof APIError) {
				throw error;
			}
			throw new APIError(0, error instanceof Error ? error.message : "Network error", "");
		}
	}

	private async requestWithMeta<T>(
		endpoint: string,
		options: RequestInit = {},
	): Promise<APIResponse<T>> {
		const url = `${this.baseURL}${endpoint}`;

		const config: RequestInit = {
			credentials: "include", // Include cookies for Safari compatibility
			cache: "no-store",
			headers: {
				"Content-Type": "application/json",
				...options.headers,
			},
			...options,
		};

		try {
			const response = await fetch(url, config);

			// Auth proxy (e.g. Authelia) issues a 302 to the login page. With
			// redirect: "manual" in the service worker the SW returns an opaque
			// redirect here instead of following it cross-origin (which would
			// CORS-fail). Reload so the browser navigates through Authelia.
			if (response.type === "opaqueredirect") {
				window.location.reload();
				throw new APIError(302, "Session expired, redirecting to login", "");
			}

			if (!response.ok) {
				if (response.status === 401) {
					window.dispatchEvent(new CustomEvent("api:unauthorized"));
				}
				// Try to parse error response
				try {
					const errorData: ApiErrorEnvelope = await response.json();
					throw extractApiError(response.status, response.statusText, errorData);
				} catch (e) {
					if (e instanceof APIError) {
						throw e;
					}
					// If parsing fails, use generic error
					throw new APIError(
						response.status,
						`HTTP ${response.status}: ${response.statusText}`,
						"",
					);
				}
			}

			const data: APIResponse<T> = await response.json();

			if (!data.success) {
				// Handle error in the success=false format
				const errorMessage =
					(typeof data.error === "object" ? data.error?.message : data.error) ||
					"API request failed";
				const errorDetails = typeof data.error === "object" ? data.error?.details || "" : "";
				throw new APIError(response.status, errorMessage, errorDetails);
			}

			return data;
		} catch (error) {
			if (error instanceof APIError) {
				throw error;
			}
			throw new APIError(0, error instanceof Error ? error.message : "Network error", "");
		}
	}

	// Queue endpoints
	async getQueue(params?: {
		limit?: number;
		offset?: number;
		status?: string;
		since?: string;
		search?: string;
		sort_by?: string;
		sort_order?: "asc" | "desc";
	}) {
		const searchParams = new URLSearchParams();
		if (params?.limit) searchParams.set("limit", params.limit.toString());
		if (params?.offset !== undefined) searchParams.set("offset", params.offset.toString());
		if (params?.status) searchParams.set("status", params.status);
		if (params?.since) searchParams.set("since", params.since);
		if (params?.search) searchParams.set("search", params.search);
		if (params?.sort_by) searchParams.set("sort_by", params.sort_by);
		if (params?.sort_order) searchParams.set("sort_order", params.sort_order);

		const query = searchParams.toString();
		return this.requestWithMeta<QueueItem[]>(`/queue${query ? `?${query}` : ""}`);
	}

	async deleteQueueItem(id: number) {
		return this.request<QueueItem>(`/queue/${id}`, { method: "DELETE" });
	}

	async deleteBulkQueueItems(ids: number[]) {
		return this.request<{ deleted_count: number; message: string }>("/queue/bulk", {
			method: "DELETE",
			headers: {
				"Content-Type": "application/json",
			},
			body: JSON.stringify({ ids }),
		});
	}

	async restartBulkQueueItems(ids: number[]) {
		return this.request<{ restarted_count: number; message: string }>("/queue/bulk/restart", {
			method: "POST",
			headers: {
				"Content-Type": "application/json",
			},
			body: JSON.stringify({ ids }),
		});
	}

	async retryQueueItem(id: number) {
		return this.request<QueueItem>(`/queue/${id}/retry`, {
			method: "POST",
		});
	}

	async cancelQueueItem(id: number) {
		return this.request<{ message: string; id: number }>(`/queue/${id}/cancel`, {
			method: "POST",
		});
	}

	async updateQueueItemPriority(id: number, priority: 1 | 2 | 3) {
		return this.request<QueueItem>(`/queue/${id}/priority`, {
			method: "PATCH",
			body: JSON.stringify({ priority }),
		});
	}

	async bulkUpdateQueueItemPriority(ids: number[], priority: 1 | 2 | 3) {
		return this.request<{ updated_count: number; skipped_count: number; message: string }>(
			"/queue/bulk/priority",
			{
				method: "PATCH",
				body: JSON.stringify({ ids, priority }),
			},
		);
	}

	async cancelBulkQueueItems(ids: number[]) {
		return this.request<{
			cancelled_count: number;
			not_processing_count: number;
			not_found_count: number;
			results: Record<string, string>;
			message: string;
		}>("/queue/bulk/cancel", {
			method: "POST",
			body: JSON.stringify({ ids }),
		});
	}

	async getQueueStats() {
		return this.request<QueueStats>("/queue/stats");
	}

	async getQueueHistory(days?: number) {
		const searchParams = new URLSearchParams();
		if (days) searchParams.set("days", days.toString());

		const query = searchParams.toString();
		return this.request<QueueHistoricalStatsResponse>(
			`/queue/stats/history${query ? `?${query}` : ""}`,
		);
	}

	async clearCompletedQueue(olderThan?: string) {
		const searchParams = new URLSearchParams();
		if (olderThan) searchParams.set("older_than", olderThan);

		const query = searchParams.toString();
		return this.request<QueueStats>(`/queue/completed${query ? `?${query}` : ""}`, {
			method: "DELETE",
		});
	}

	async clearFailedQueue(olderThan?: string) {
		const searchParams = new URLSearchParams();
		if (olderThan) searchParams.set("older_than", olderThan);

		const query = searchParams.toString();
		return this.request<QueueStats>(`/queue/failed${query ? `?${query}` : ""}`, {
			method: "DELETE",
		});
	}

	async clearPendingQueue(olderThan?: string) {
		const searchParams = new URLSearchParams();
		if (olderThan) searchParams.set("older_than", olderThan);

		const query = searchParams.toString();
		return this.request<QueueStats>(`/queue/pending${query ? `?${query}` : ""}`, {
			method: "DELETE",
		});
	}

	// Health endpoints
	async getHealth(params?: {
		limit?: number;
		offset?: number;
		status?: string;
		since?: string;
		search?: string;
		sort_by?: string;
		sort_order?: "asc" | "desc";
	}) {
		const searchParams = new URLSearchParams();
		if (params?.limit) searchParams.set("limit", params.limit.toString());
		if (params?.offset !== undefined) searchParams.set("offset", params.offset.toString());
		if (params?.status) searchParams.set("status", params.status);
		if (params?.since) searchParams.set("since", params.since);
		if (params?.search) searchParams.set("search", params.search);
		if (params?.sort_by) searchParams.set("sort_by", params.sort_by);
		if (params?.sort_order) searchParams.set("sort_order", params.sort_order);

		const query = searchParams.toString();
		return this.requestWithMeta<FileHealth[]>(`/health${query ? `?${query}` : ""}`);
	}

	async deleteHealthItem(id: number, options?: { deleteMeta?: boolean; deleteSymlink?: boolean }) {
		const searchParams = new URLSearchParams();
		if (options?.deleteMeta) searchParams.set("delete_meta", "true");
		if (options?.deleteSymlink) searchParams.set("delete_symlink", "true");
		const query = searchParams.toString();
		return this.request<FileHealth>(`/health/${id}${query ? `?${query}` : ""}`, {
			method: "DELETE",
		});
	}

	async deleteBulkHealthItems(
		filePaths: string[],
		options?: { deleteMeta?: boolean; deleteSymlink?: boolean },
	) {
		return this.request<{
			message: string;
			deleted_count: number;
			file_paths: string[];
			deleted_at: string;
			meta_deleted_count?: number;
			symlink_deleted_count?: number;
		}>("/health/bulk/delete", {
			method: "POST",
			body: JSON.stringify({
				file_paths: filePaths,
				delete_meta: options?.deleteMeta ?? false,
				delete_symlink: options?.deleteSymlink ?? false,
			}),
		});
	}

	async restartBulkHealthItems(filePaths: string[]) {
		return this.request<{
			message: string;
			restarted_count: number;
			file_paths: string[];
			restarted_at: string;
		}>("/health/bulk/restart", {
			method: "POST",
			body: JSON.stringify({ file_paths: filePaths }),
		});
	}

	async repairBulkHealthItems(filePaths: string[]) {
		return this.request<{
			message: string;
			success_count: number;
			failed_count: number;
			errors: Record<string, string>;
		}>("/health/bulk/repair", {
			method: "POST",
			body: JSON.stringify({ file_paths: filePaths }),
		});
	}

	async repairHealthItem(id: number, resetRepairRetryCount?: boolean) {
		return this.request<FileHealth>(`/health/${id}/repair`, {
			method: "POST",
			body: JSON.stringify({ reset_repair_retry_count: resetRepairRetryCount }),
		});
	}

	async getHealthStats() {
		return this.request<HealthStats>("/health/stats");
	}

	async resetAllHealthChecks() {
		return this.request<{
			message: string;
			restarted_count: number;
			restarted_at: string;
		}>("/health/reset-all", {
			method: "POST",
		});
	}

	async regenerateSymlinks(filePaths?: string[], useImportPath?: boolean) {
		return this.request<{
			message: string;
			files_processed: number;
			success_count: number;
			errors: string[];
			error_count: number;
			warning?: string;
			completed_at: string;
		}>("/health/regenerate-symlinks", {
			method: "POST",
			body: JSON.stringify({ file_paths: filePaths, use_import_path: useImportPath ?? false }),
		});
	}

	async cleanupHealth(params?: HealthCleanupRequest) {
		return this.request<HealthCleanupResponse>("/health/cleanup", {
			method: "DELETE",
			body: JSON.stringify(params),
		});
	}

	async addHealthCheck(data: HealthCheckRequest) {
		return this.request<{ message: string }>("/health/check", {
			method: "POST",
			body: JSON.stringify(data),
		});
	}

	async getHealthWorkerStatus() {
		return this.request<HealthWorkerStatus>("/health/worker/status");
	}

	async getLibrarySyncStatus() {
		return this.request<LibrarySyncStatus>("/health/library-sync/status");
	}

	async startLibrarySync() {
		return this.request<{ message: string }>("/health/library-sync/start", {
			method: "POST",
		});
	}

	async cancelLibrarySync() {
		return this.request<{ message: string }>("/health/library-sync/cancel", {
			method: "POST",
		});
	}

	async getPoolMetrics() {
		return this.request<PoolMetrics>("/system/pool/metrics");
	}

	async getProviderHistoricalStats(days = 30, interval = "daily") {
		return this.request<ProviderHistoricalStatsResponse>(
			`/system/provider-stats?days=${days}&interval=${interval}`,
		);
	}

	async getProviderSpeedHistory(days = 30) {
		return this.request<ProviderSpeedTestHistoryResponse>(
			`/system/provider-speed-history?days=${days}`,
		);
	}

	async directHealthCheck(id: number) {
		return this.request<{
			message: string;
			id: number;
			file_path: string;
			old_status: string;
			new_status: string;
			checked_at: string;
			health_data: FileHealth;
		}>(`/health/${id}/check-now`, {
			method: "POST",
		});
	}

	async setHealthPriority(id: number, priority: HealthPriority) {
		return this.request<{
			success: boolean;
			message: string;
			priority: HealthPriority;
		}>(`/health/${id}/priority`, {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ priority }),
		});
	}

	async unmaskHealthItem(id: number) {
		return this.request<{
			message: string;
			id: number;
			file_path: string;
			updated_at: string;
			health_data: FileHealth;
		}>(`/health/${id}/unmask`, {
			method: "POST",
		});
	}

	async cancelHealthCheck(id: number) {
		return this.request<{
			message: string;
			id: number;
			file_path: string;
			old_status: string;
			new_status: string;
			cancelled_at: string;
			health_data: FileHealth;
		}>(`/health/${id}/cancel`, {
			method: "POST",
		});
	}

	// File metadata endpoints
	async getFileMetadata(path: string) {
		return this.request<FileMetadata>(`/files/info?path=${encodeURIComponent(path)}`);
	}

	async getActiveStreams() {
		return this.request<ActiveStream[]>("/files/active-streams?artwork=dashboard");
	}

	async getActiveGames() {
		return this.request<ActiveGame[]>("/game-library/now-playing");
	}

	activeGameArtworkURL(id: string) {
		return `${this.baseURL}/game-library/now-playing/artwork/${encodeURIComponent(id)}`;
	}

	async getStreamHistory() {
		return this.request<ActiveStream[]>("/files/streams/history");
	}

	async exportMetadataToNZB(path: string): Promise<Blob> {
		const url = `${this.baseURL}/files/export-nzb?path=${encodeURIComponent(path)}`;

		const response = await fetch(url, {
			credentials: "include",
			headers: {
				Accept: "application/x-nzb",
			},
		});

		if (!response.ok) {
			const errorData = await response.json();
			throw new APIError(
				response.status,
				errorData.message || `HTTP ${response.status}: ${response.statusText}`,
				errorData.details || "",
			);
		}

		return response.blob();
	}

	async batchExportNZBs(rootPath: string): Promise<Blob> {
		const url = `${this.baseURL}/files/export-batch`;

		const response = await fetch(url, {
			method: "POST",
			credentials: "include",
			headers: {
				"Content-Type": "application/json",
				Accept: "application/zip",
			},
			body: JSON.stringify({
				root_path: rootPath,
			}),
		});

		if (!response.ok) {
			const errorData = await response.json();
			throw new APIError(
				response.status,
				errorData.message || `HTTP ${response.status}: ${response.statusText}`,
				errorData.details || "",
			);
		}

		return response.blob();
	}

	// Authentication endpoints
	async getCurrentUser() {
		return this.request<User>("/user");
	}

	async refreshToken() {
		return this.request<AuthResponse>("/user/refresh", {
			method: "POST",
		});
	}

	async logout() {
		return this.request<AuthResponse>("/user/logout", {
			method: "POST",
		});
	}

	async regenerateAPIKey() {
		return this.request<{ api_key: string; message: string }>("/user/api-key/regenerate", {
			method: "POST",
		});
	}

	async changeOwnPassword(data: ChangeOwnPasswordRequest) {
		return this.request<AuthResponse>("/user/password", {
			method: "PUT",
			body: JSON.stringify(data),
		});
	}

	async registerArrsWebhooks() {
		return this.request<{ message: string }>("/arrs/webhook/register", {
			method: "POST",
		});
	}

	async registerArrsDownloadClients() {
		return this.request<{ message: string }>("/arrs/download-client/register", {
			method: "POST",
		});
	}

	async testArrsDownloadClients() {
		return this.request<Record<string, string>>("/arrs/download-client/test", {
			method: "POST",
		});
	}

	// Direct authentication methods
	async login(password: string) {
		return this.request<AuthResponse>("/auth/login", {
			method: "POST",
			body: JSON.stringify({ password }),
		});
	}

	async register(password: string) {
		return this.request<AuthResponse>("/auth/register", {
			method: "POST",
			body: JSON.stringify({ password }),
		});
	}

	async clearServerPassword() {
		return this.request<{ message: string }>("/auth/password", {
			method: "DELETE",
		});
	}

	async checkRegistrationStatus() {
		return this.request<{
			registration_enabled: boolean;
			setup_required: boolean;
			password_configured: boolean;
			user_count: number;
		}>("/auth/registration-status");
	}

	async getAuthConfig() {
		return this.request<{ login_required: boolean }>("/auth/config");
	}

	async resetAdminPassword(newPassword: string) {
		return this.request<{ message: string }>("/auth/reset-admin-password", {
			method: "POST",
			body: JSON.stringify({ new_password: newPassword }),
		});
	}

	// Configuration endpoints
	async getConfig() {
		return this.request<ConfigResponse>("/config");
	}

	async getTaterPlayers() {
		return this.request<TaterPlayersConfig>("/tater/players");
	}

	async createTaterPairingCode(name?: string) {
		return this.request<TaterPairingCodeCreateResponse>("/tater/players/codes", {
			method: "POST",
			body: JSON.stringify({ name: name ?? "" }),
		});
	}

	async renameTaterPlayer(id: string, name: string) {
		return this.request<{ id: string; name: string }>(`/tater/players/${encodeURIComponent(id)}`, {
			method: "PATCH",
			body: JSON.stringify({ name }),
		});
	}

	async linkTaterPlayerDisplay(id: string, displayId: string) {
		return this.request<{
			id: string;
			linked_display_id?: string;
		}>(`/tater/players/${encodeURIComponent(id)}`, {
			method: "PATCH",
			body: JSON.stringify({
				linked_display_id: displayId,
			}),
		});
	}

	async revokeTaterPlayer(id: string) {
		return this.request<{ message: string }>(`/tater/players/${encodeURIComponent(id)}`, {
			method: "DELETE",
		});
	}

	async getTaterAdminState() {
		return this.request<TaterAdminState>("/tater/core/admin");
	}

	async createTaterCorePairingCode(name?: string) {
		return this.request<TaterPairingCodeCreateResponse>("/tater/core/codes", {
			method: "POST",
			body: JSON.stringify({ name: name ?? "" }),
		});
	}

	async revokeTaterCore(id: string) {
		return this.request<{ message: string }>(`/tater/core/connections/${encodeURIComponent(id)}`, {
			method: "DELETE",
		});
	}

	async clearTaterViewingHistory(profileId?: string) {
		const query = profileId ? `?profile_id=${encodeURIComponent(profileId)}` : "";
		return this.request<{ message: string }>(`/tater/viewing/history${query}`, {
			method: "DELETE",
		});
	}

	async updateConfigSection(section: ConfigSection, config: ConfigUpdateRequest) {
		return this.request<ConfigResponse>(`/config/${section}`, {
			method: "PATCH",
			body: JSON.stringify(config),
		});
	}

	async getTubeTVCommercials() {
		return this.request<TubeTVCommercialLibrary>("/tube-tv/commercials");
	}

	async getTubeTVBumpers() {
		return this.request<TubeTVBumperLibrary>("/tube-tv/bumpers");
	}

	async getTaterBumpers() {
		return this.request<TaterBumperLibrary>("/tater-bumpers");
	}

	async uploadTaterBumpers(files: FileList | File[]) {
		const formData = new FormData();
		for (const file of Array.from(files)) {
			formData.append("files", file);
		}
		return this.request<TaterBumperLibrary>("/tater-bumpers/upload", {
			method: "POST",
			headers: {},
			body: formData,
		});
	}

	async deleteTaterBumper(name: string) {
		const params = new URLSearchParams({ name });
		return this.request<TaterBumperLibrary>(`/tater-bumpers/file?${params}`, {
			method: "DELETE",
		});
	}

	async getTubeTVLocalLibrary(params?: {
		categoryId?: string;
		sourceIndex?: number;
		path?: string;
	}) {
		const searchParams = new URLSearchParams();
		if (params?.categoryId) searchParams.set("category_id", params.categoryId);
		if (params?.sourceIndex !== undefined) searchParams.set("source", String(params.sourceIndex));
		if (params?.path) searchParams.set("path", params.path);
		const query = searchParams.toString();
		return this.request<TubeTVLocalLibraryResponse>(
			`/tube-tv/local-library${query ? `?${query}` : ""}`,
		);
	}

	async searchTubeTVLogos(query: string, limit = 60) {
		const params = new URLSearchParams();
		if (query.trim()) params.set("q", query.trim());
		params.set("limit", String(limit));
		return this.request<TubeTVLogoSearchResponse>(`/tube-tv/logos/search?${params}`);
	}

	async getTubeTVGuide() {
		return this.request<TubeTVGuideResponse>("/tube-tv/guide");
	}

	async rebuildTubeTVGuide() {
		return this.request<TubeTVGuideResponse>("/tube-tv/guide/rebuild", {
			method: "POST",
		});
	}

	async createTubeTVCommercialCategory(name: string) {
		return this.request<TubeTVCommercialLibrary>("/tube-tv/commercials/category", {
			method: "POST",
			body: JSON.stringify({ name }),
		});
	}

	async uploadTubeTVCommercials(category: string, files: FileList | File[]) {
		const formData = new FormData();
		formData.set("category", category);
		for (const file of Array.from(files)) {
			formData.append("files", file);
		}

		return this.request<TubeTVCommercialLibrary>("/tube-tv/commercials/upload", {
			method: "POST",
			headers: {},
			body: formData,
		});
	}

	async deleteTubeTVCommercialFile(category: string, name: string) {
		const params = new URLSearchParams({ category, name });
		return this.request<TubeTVCommercialLibrary>(`/tube-tv/commercials/file?${params}`, {
			method: "DELETE",
		});
	}

	async deleteTubeTVCommercialCategory(category: string) {
		const params = new URLSearchParams({ category });
		return this.request<TubeTVCommercialLibrary>(`/tube-tv/commercials/category?${params}`, {
			method: "DELETE",
		});
	}

	async createTubeTVBumperGroup(name: string, placement: "before" | "after" | "both") {
		return this.request<TubeTVBumperLibrary>("/tube-tv/bumpers/group", {
			method: "POST",
			body: JSON.stringify({ name, placement }),
		});
	}

	async uploadTubeTVBumpers(
		group: string,
		placement: "before" | "after" | "both",
		files: FileList | File[],
	) {
		const formData = new FormData();
		formData.set("group", group);
		formData.set("placement", placement);
		for (const file of Array.from(files)) {
			formData.append("files", file);
		}
		return this.request<TubeTVBumperLibrary>("/tube-tv/bumpers/upload", {
			method: "POST",
			headers: {},
			body: formData,
		});
	}

	async deleteTubeTVBumperFile(placement: string, group: string, name: string) {
		const params = new URLSearchParams({ placement, group, name });
		return this.request<TubeTVBumperLibrary>(`/tube-tv/bumpers/file?${params}`, {
			method: "DELETE",
		});
	}

	async deleteTubeTVBumperGroup(placement: string, group: string) {
		const params = new URLSearchParams({ placement, group });
		return this.request<TubeTVBumperLibrary>(`/tube-tv/bumpers/group?${params}`, {
			method: "DELETE",
		});
	}

	async reloadConfig() {
		return this.request<ConfigResponse>("/config/reload", {
			method: "POST",
		});
	}

	async publicAccess(settings?: Pick<PublicLibrary, "revision" | "playlists">) {
		return this.request<PublicLibrary>(
			"/public-access",
			settings ? { method: "POST", body: JSON.stringify(settings) } : {},
		);
	}

	async taterFoil(settings?: FoilSettings & { password?: string }) {
		return this.request<FoilStatus>(
			"/game-library/tater-foil",
			settings ? { method: "POST", body: JSON.stringify(settings) } : {},
		);
	}

	async gameShare(
		service: "netiso" | "mister" | "xbox360" | "rom-share",
		settings?: GameShareSettings & { password?: string },
	) {
		return this.request<GameShareStatus>(
			"/game-library/" + service,
			settings ? { method: "POST", body: JSON.stringify(settings) } : {},
		);
	}

	async cancelGamePacking() {
		return this.request<GameDashboard>("/game-library/taterpak", {
			method: "POST",
			body: JSON.stringify({ action: "cancel" }),
		});
	}

	async managedGames(system: string) {
		return this.request<ManagedGame[]>(
			"/game-library/taterpak?system=" + encodeURIComponent(system),
		);
	}

	async uploadSwitchKeys(file: File) {
		return this.request<GameDashboard>("/game-library/taterpak/switch-keys", {
			method: "POST",
			headers: { "Content-Type": "application/octet-stream" },
			body: file,
		});
	}

	gameDownload(id: string, format: "tpak" | "rom") {
		return `${this.baseURL}/game-library/taterpak/${encodeURIComponent(id)}/${format}`;
	}

	async manageGames(
		action: "manage" | "restore" | "discard",
		system: string,
		revision: string,
		options: { id?: string; deleteOriginals?: boolean; backupsOnly?: boolean } = {},
	) {
		return this.request<GameDashboard>("/game-library/taterpak", {
			method: "POST",
			body: JSON.stringify({ action, system, revision, ...options, confirmed: true }),
		});
	}

	async gameLibrary(settings?: GameSettings) {
		return this.request<GameDashboard>(
			"/game-library",
			settings ? { method: "POST", body: JSON.stringify(settings) } : {},
		);
	}
	async getLocalMediaLibrary(params?: {
		type?: string;
		category_id?: string;
		q?: string;
		missing_only?: boolean;
		limit?: number;
		offset?: number;
	}) {
		const searchParams = new URLSearchParams();
		if (params?.type) searchParams.set("type", params.type);
		if (params?.category_id) searchParams.set("category_id", params.category_id);
		if (params?.q) searchParams.set("q", params.q);
		if (params?.missing_only) searchParams.set("missing_only", "true");
		if (params?.limit !== undefined) searchParams.set("limit", String(params.limit));
		if (params?.offset !== undefined) searchParams.set("offset", String(params.offset));
		const query = searchParams.toString();
		return this.request<LocalMediaLibraryResponse>(
			`/local-media/library${query ? `?${query}` : ""}`,
		);
	}

	async getLocalMediaScanStatus() {
		return this.request<LocalMediaScanStatus>("/local-media/scan");
	}

	async getMediaMarkerStatus() {
		return this.request<MediaMarkerStatus>("/media-markers/status");
	}

	async getSeekPreviewStatus() {
		return this.request<SeekPreviewStatus>("/seek-previews/status");
	}

	async scanSeekPreviews() {
		return this.request<SeekPreviewStatus>("/seek-previews/scan", { method: "POST" });
	}

	async scanMediaMarkers() {
		return this.request<MediaMarkerStatus>("/media-markers/scan", {
			method: "POST",
		});
	}

	async startLocalMediaScan(
		scrapeMissingArtwork = false,
		artworkLibraryType?: string,
		scanMediaMarkers = false,
	) {
		return this.request<LocalMediaScanStatus>("/local-media/scan", {
			method: "POST",
			body: JSON.stringify({
				scrape_missing_artwork: scrapeMissingArtwork,
				artwork_library_type: artworkLibraryType,
				scan_media_markers: scanMediaMarkers,
			}),
		});
	}

	async refreshLocalMediaAlbumArtwork(albumId: string, force = false) {
		return this.request<LocalMediaMusicAlbum>("/local-media/music/artwork/refresh", {
			method: "POST",
			body: JSON.stringify({ album_id: albumId, force }),
		});
	}

	async updateLocalMediaAlbumArtwork(albumId: string, locked: boolean) {
		return this.request<LocalMediaMusicAlbum>("/local-media/music/artwork", {
			method: "PATCH",
			body: JSON.stringify({ album_id: albumId, locked }),
		});
	}

	async refreshLocalMediaVideoArtwork(mediaId: string, force = false) {
		return this.request<LocalMediaVideo>("/local-media/video/artwork/refresh", {
			method: "POST",
			body: JSON.stringify({ media_id: mediaId, force }),
		});
	}

	async testLocalMediaTMDBKey(apiKey = "") {
		return this.request<{ valid: boolean; message: string }>("/local-media/tmdb/test", {
			method: "POST",
			body: JSON.stringify({ api_key: apiKey }),
		});
	}

	// System endpoints
	async restartServer(force = false) {
		return this.request<{ message: string; timestamp: string }>("/system/restart", {
			method: "POST",
			body: JSON.stringify({ force }),
		});
	}

	async getSystemBrowse(path?: string) {
		const searchParams = new URLSearchParams();
		if (path) searchParams.set("path", path);

		const query = searchParams.toString();
		return this.request<SystemBrowseResponse>(`/system/browse${query ? `?${query}` : ""}`);
	}

	async getTranscodingStatus() {
		return this.request<TranscodingHardwareStatus>("/system/transcoding-status");
	}

	async detectTranscodingHardware() {
		return this.request<TranscodingHardwareDetection>("/system/transcoding-detect");
	}

	async detectUpscalingCompatibility() {
		return this.request<UpscalingCompatibilityDetection>("/system/upscaling-detect");
	}

	async detectHDREnhancementCompatibility() {
		return this.request<HDREnhancementCompatibilityDetection>("/system/hdr-enhancement-detect");
	}

	async detectLibraryOptimizerCapabilities() {
		return this.request<LibraryOptimizerCapabilities>("/system/library-optimizer-detect");
	}

	async getLibraryOptimizerStatus() {
		return this.request<LibraryOptimizerStatus>("/library-optimizer/status");
	}

	async getLibraryOptimizerHistory(
		params: { status?: string; search?: string; offset?: number; limit?: number } = {},
	) {
		const searchParams = new URLSearchParams();
		if (params.status && params.status !== "all") searchParams.set("status", params.status);
		if (params.search) searchParams.set("search", params.search);
		if (params.offset) searchParams.set("offset", String(params.offset));
		if (params.limit) searchParams.set("limit", String(params.limit));
		const query = searchParams.toString();
		return this.request<LibraryOptimizerHistory>(
			`/library-optimizer/history${query ? `?${query}` : ""}`,
		);
	}

	async analyzeLibraryOptimizer() {
		return this.request<LibraryOptimizerAnalysis>("/library-optimizer/analyze", {
			method: "POST",
		});
	}

	async startLibraryOptimizer() {
		return this.request<LibraryOptimizerStatus>("/library-optimizer/start", {
			method: "POST",
		});
	}

	async setLibraryOptimizerPaused(paused: boolean) {
		return this.request<LibraryOptimizerStatus>("/library-optimizer/pause", {
			method: "PATCH",
			body: JSON.stringify({ paused }),
		});
	}

	async cancelLibraryOptimizer() {
		return this.request<LibraryOptimizerStatus>("/library-optimizer", {
			method: "DELETE",
		});
	}

	async getSystemStats() {
		return this.request<SystemStatsResponse>("/system/stats");
	}

	async resetSystemStats(params?: {
		duration?: string;
		reset_peak?: boolean;
		reset_totals?: boolean;
		reset_history?: boolean;
		reset_queue?: boolean;
		reset_provider_errors?: boolean;
	}) {
		const searchParams = new URLSearchParams();
		if (params?.duration) searchParams.set("duration", params.duration);
		if (params?.reset_peak) searchParams.set("reset_peak", "true");
		if (params?.reset_totals) searchParams.set("reset_totals", "true");
		if (params?.reset_history) searchParams.set("reset_history", "true");
		if (params?.reset_queue) searchParams.set("reset_queue", "true");
		if (params?.reset_provider_errors) searchParams.set("reset_provider_errors", "true");

		const query = searchParams.toString();
		return this.request<{ message: string }>(`/system/stats/reset${query ? `?${query}` : ""}`, {
			method: "POST",
		});
	}

	async getIndexerStats() {
		return this.request<
			{
				indexer: string;
				total_imports: number;
				success_count: number;
				failed_count: number;
				last_24h_count: number;
				success_rate: number;
				last_seen_at: string;
			}[]
		>("/system/indexer-stats");
	}

	async cleanupIndexerStats(params: { hours?: number; indexer?: string }) {
		const queryParams = new URLSearchParams();
		if (params.hours !== undefined) queryParams.append("hours", params.hours.toString());
		if (params.indexer !== undefined) queryParams.append("indexer", params.indexer);

		return this.request<{ pruned_rows: number; hours?: number }>(
			`/system/indexer-stats/cleanup?${queryParams.toString()}`,
			{
				method: "DELETE",
			},
		);
	}

	// Provider endpoints
	async testProvider(data: ProviderTestRequest) {
		return this.request<ProviderTestResponse>("/providers/test", {
			method: "POST",
			body: JSON.stringify(data),
		});
	}

	async testProviderSpeed(id: string) {
		return this.request<{ speed_mbps: number; duration_seconds: number }>(
			`/providers/${id}/speedtest`,
			{
				method: "POST",
			},
		);
	}

	async tuneProviderPipeline(id: string) {
		return this.request<PipelineTuneResponse>(`/providers/${id}/tune-pipeline`, {
			method: "POST",
		});
	}

	async createProvider(data: ProviderCreateRequest) {
		return this.request<ProviderConfig>("/providers", {
			method: "POST",
			body: JSON.stringify(data),
		});
	}

	async updateProvider(id: string, data: Partial<ProviderUpdateRequest>) {
		return this.request<ProviderConfig>(`/providers/${id}`, {
			method: "PUT",
			body: JSON.stringify(data),
		});
	}

	async deleteProvider(id: string) {
		return this.request<{ message: string }>(`/providers/${id}`, {
			method: "DELETE",
		});
	}

	async resetProviderQuota(id: string) {
		return this.request<{ message: string }>(`/providers/${id}/reset-quota`, {
			method: "POST",
		});
	}

	async reorderProviders(data: ProviderReorderRequest) {
		return this.request<ProviderConfig[]>("/providers/reorder", {
			method: "PUT",
			body: JSON.stringify(data),
		});
	}

	// Manual Scan endpoints
	async startManualScan(data: ManualScanRequest) {
		return this.request<ScanStatusResponse>("/import/scan", {
			method: "POST",
			body: JSON.stringify(data),
		});
	}

	async getScanStatus() {
		return this.request<ScanStatusResponse>("/import/scan/status");
	}

	async getImportHistory(limit?: number) {
		const searchParams = new URLSearchParams();
		if (limit) searchParams.set("limit", limit.toString());

		const query = searchParams.toString();
		return this.request<ImportHistoryItem[]>(`/import/history${query ? `?${query}` : ""}`);
	}

	async cancelScan() {
		return this.request<ScanStatusResponse>("/import/scan", {
			method: "DELETE",
		});
	}

	// Native upload endpoint using cookie authentication
	async uploadToQueue(
		file: File,
		category?: string,
		priority?: number,
		relativePath?: string,
	): Promise<APIResponse<QueueItem>> {
		const formData = new FormData();
		formData.append("file", file);
		if (category) {
			formData.append("category", category);
		}
		if (priority !== undefined) {
			formData.append("priority", priority.toString());
		}
		if (relativePath) {
			formData.append("relative_path", relativePath);
		}

		return this.request<APIResponse<QueueItem>>("/queue/upload", {
			method: "POST",
			body: formData,
			// Don't set Content-Type header - let browser set it with boundary for multipart/form-data
			headers: {},
		});
	}

	async uploadNZBLnks(
		links: string[],
		category?: string,
		priority?: number,
		relativePath?: string,
	): Promise<UploadNZBLnkResponse> {
		return this.request<UploadNZBLnkResponse>("/queue/upload-nzblnk", {
			method: "POST",
			body: JSON.stringify({
				links,
				category: category || undefined,
				priority: priority ?? undefined,
				relative_path: relativePath || undefined,
			}),
		});
	}

	async searchNZBByName(
		name: string,
		password?: string,
		category?: string,
		priority?: number,
		relativePath?: string,
	): Promise<{ queue_id: number; title: string; indexer: string }> {
		return this.request("/queue/upload-by-name", {
			method: "POST",
			body: JSON.stringify({
				name,
				password: password || undefined,
				category: category || undefined,
				priority: priority ?? undefined,
				relative_path: relativePath || undefined,
			}),
		});
	}

	async addTestQueueItem(size: "100MB" | "1GB" | "10GB") {
		return this.request<APIResponse<QueueItem>>("/queue/test", {
			method: "POST",
			body: JSON.stringify({ size }),
		});
	}

	// Update endpoints
	async checkUpdateStatus(channel: UpdateChannel): Promise<UpdateStatusResponse> {
		return this.request<UpdateStatusResponse>(`/system/update/status?channel=${channel}`);
	}

	async applyUpdate(channel: UpdateChannel, force = false): Promise<{ message: string }> {
		return this.request<{ message: string }>("/system/update/apply", {
			method: "POST",
			body: JSON.stringify({ channel, force }),
		});
	}

	async getLogs(params?: { level?: string; limit?: number }): Promise<LogEntry[]> {
		const searchParams = new URLSearchParams();
		if (params?.level) searchParams.set("level", params.level);
		if (params?.limit) searchParams.set("limit", params.limit.toString());
		const query = searchParams.toString();
		return this.request<LogEntry[]>(`/logs${query ? `?${query}` : ""}`);
	}
}

// Export a default instance
export const apiClient = new APIClient();
