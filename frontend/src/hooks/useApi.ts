import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiClient } from "../api/client";
import type { HealthCleanupRequest, HealthPriority } from "../types/api";
import type { LocalMediaLibraryType } from "../types/config";

// Queue hooks
export const useQueue = (params?: {
	limit?: number;
	offset?: number;
	status?: string;
	since?: string;
	search?: string;
	sort_by?: string;
	sort_order?: "asc" | "desc";
	refetchInterval?: number;
}) => {
	return useQuery({
		queryKey: ["queue", params],
		queryFn: () => apiClient.getQueue(params),
		refetchInterval: params?.refetchInterval,
	});
};

export const useQueueStats = (refetchInterval?: number) => {
	return useQuery({
		queryKey: ["queue", "stats"],
		queryFn: () => apiClient.getQueueStats(),
		refetchInterval,
	});
};

export const useQueueHistory = (days?: number) => {
	return useQuery({
		queryKey: ["queue", "history", days],
		queryFn: () => apiClient.getQueueHistory(days),
		// Refetch historical stats less frequently (every 5 minutes)
		refetchInterval: 5 * 60 * 1000,
	});
};

export const useDeleteQueueItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.deleteQueueItem(id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useDeleteBulkQueueItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (ids: number[]) => apiClient.deleteBulkQueueItems(ids),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useRestartBulkQueueItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (ids: number[]) => apiClient.restartBulkQueueItems(ids),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
		},
	});
};

export const useRetryQueueItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.retryQueueItem(id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useCancelQueueItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.cancelQueueItem(id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue-stats"] });
		},
	});
};

export const useUpdateQueueItemPriority = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({ id, priority }: { id: number; priority: 1 | 2 | 3 }) =>
			apiClient.updateQueueItemPriority(id, priority),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useBulkUpdateQueueItemPriority = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({ ids, priority }: { ids: number[]; priority: 1 | 2 | 3 }) =>
			apiClient.bulkUpdateQueueItemPriority(ids, priority),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useBulkCancelQueueItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (ids: number[]) => apiClient.cancelBulkQueueItems(ids),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue-stats"] });
		},
	});
};

export const useClearCompletedQueue = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (olderThan?: string) => apiClient.clearCompletedQueue(olderThan),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useClearFailedQueue = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (olderThan?: string) => apiClient.clearFailedQueue(olderThan),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useClearPendingQueue = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (olderThan?: string) => apiClient.clearPendingQueue(olderThan),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

// Health hooks
export const useHealth = (params?: {
	limit?: number;
	offset?: number;
	status?: string;
	since?: string;
	search?: string;
	sort_by?: string;
	sort_order?: "asc" | "desc";
	refetchInterval?: number;
}) => {
	return useQuery({
		queryKey: ["health", params],
		queryFn: () => apiClient.getHealth(params),
		refetchInterval: false,
	});
};

export const useHealthStats = () => {
	return useQuery({
		queryKey: ["health", "stats"],
		queryFn: () => apiClient.getHealthStats(),
	});
};

export const useResetAllHealthChecks = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: () => apiClient.resetAllHealthChecks(),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
			queryClient.invalidateQueries({ queryKey: ["health", "stats"] });
		},
	});
};

interface RegenerateSymlinksParams {
	filePaths?: string[];
	useImportPath?: boolean;
}

export const useRegenerateSymlinks = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (params?: RegenerateSymlinksParams) =>
			apiClient.regenerateSymlinks(params?.filePaths, params?.useImportPath),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
			queryClient.invalidateQueries({ queryKey: ["health", "stats"] });
		},
	});
};

export const useDeleteHealthItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({
			id,
			deleteMeta,
			deleteSymlink,
		}: {
			id: number;
			deleteMeta?: boolean;
			deleteSymlink?: boolean;
		}) => apiClient.deleteHealthItem(id, { deleteMeta, deleteSymlink }),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useDeleteBulkHealthItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({
			filePaths,
			deleteMeta,
			deleteSymlink,
		}: {
			filePaths: string[];
			deleteMeta?: boolean;
			deleteSymlink?: boolean;
		}) => apiClient.deleteBulkHealthItems(filePaths, { deleteMeta, deleteSymlink }),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useRestartBulkHealthItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (filePaths: string[]) => apiClient.restartBulkHealthItems(filePaths),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useRepairBulkHealthItems = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (filePaths: string[]) => apiClient.repairBulkHealthItems(filePaths),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useRepairHealthItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({ id, resetRepairRetryCount }: { id: number; resetRepairRetryCount?: boolean }) =>
			apiClient.repairHealthItem(id, resetRepairRetryCount),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useCleanupHealth = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (params?: HealthCleanupRequest) => apiClient.cleanupHealth(params),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

// ... surrounding code ...
export const useAddHealthCheck = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (data: { file_path: string; source_nzb_path: string; priority?: HealthPriority }) =>
			apiClient.addHealthCheck(data),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useHealthWorkerStatus = () => {
	return useQuery({
		queryKey: ["health", "worker", "status"],
		queryFn: () => apiClient.getHealthWorkerStatus(),
		refetchInterval: 5000,
	});
};

export const usePoolMetrics = () => {
	return useQuery({
		queryKey: ["system", "pool", "metrics"],
		queryFn: () => apiClient.getPoolMetrics(),
		refetchInterval: 5000, // Refetch every 5 seconds
	});
};

export const useProviderHistoricalStats = (days = 30, interval = "daily") => {
	return useQuery({
		queryKey: ["system", "provider-stats", days, interval],
		queryFn: () => apiClient.getProviderHistoricalStats(days, interval),
		refetchInterval: 60000, // Refetch every minute
		// Keep previous range visible while a new range loads (no spinner flash).
		placeholderData: keepPreviousData,
	});
};

export const useProviderSpeedHistory = (days = 30) => {
	return useQuery({
		queryKey: ["system", "provider-speed-history", days],
		queryFn: () => apiClient.getProviderSpeedHistory(days),
		refetchInterval: 60000, // Refetch every minute
		placeholderData: keepPreviousData,
	});
};

export const useTestProviderSpeed = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: string) => apiClient.testProviderSpeed(id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["system", "provider-speed-history"] });
			queryClient.invalidateQueries({ queryKey: ["system", "pool", "metrics"] });
		},
	});
};

export const useActiveStreams = () => {
	return useQuery({
		queryKey: ["files", "active-streams"],
		queryFn: () => apiClient.getActiveStreams(),
		refetchInterval: 3000, // Refetch every 3 seconds for liveliness
	});
};

export const useActiveGames = () => {
	return useQuery({
		queryKey: ["game-library", "now-playing"],
		queryFn: () => apiClient.getActiveGames(),
		refetchInterval: 3000,
	});
};

export const useStreamHistory = () => {
	return useQuery({
		queryKey: ["files", "streams", "history"],
		queryFn: () => apiClient.getStreamHistory(),
		refetchInterval: 10000,
	});
};

export const useDirectHealthCheck = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.directHealthCheck(id),
		onSuccess: () => {
			// Immediately refresh health data to show "checking" status
			queryClient.invalidateQueries({ queryKey: ["health"] });
			queryClient.invalidateQueries({ queryKey: ["health", "worker", "status"] });
		},
	});
};

export const useSetHealthPriority = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({ id, priority }: { id: number; priority: HealthPriority }) =>
			apiClient.setHealthPriority(id, priority),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useUnmaskHealthItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.unmaskHealthItem(id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["health"] });
		},
	});
};

export const useCancelHealthCheck = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (id: number) => apiClient.cancelHealthCheck(id),
		onSuccess: () => {
			// Immediately refresh health data to show cancelled status
			queryClient.invalidateQueries({ queryKey: ["health"] });
			queryClient.invalidateQueries({ queryKey: ["health", "worker", "status"] });
		},
	});
};

// Manual Scan hooks
export const useScanStatus = (refetchInterval?: number) => {
	return useQuery({
		queryKey: ["scan", "status"],
		queryFn: () => apiClient.getScanStatus(),
		refetchInterval: refetchInterval,
	});
};

export const useStartManualScan = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (path: string) => apiClient.startManualScan({ path }),
		onSuccess: () => {
			// Invalidate scan status to update immediately
			queryClient.invalidateQueries({ queryKey: ["scan", "status"] });
			// Invalidate queue to refresh when scan completes
			queryClient.invalidateQueries({ queryKey: ["queue"] });
		},
	});
};

export const useCancelScan = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: () => apiClient.cancelScan(),
		onSuccess: () => {
			// Invalidate scan status to update immediately
			queryClient.invalidateQueries({ queryKey: ["scan", "status"] });
		},
	});
};

export const useImportHistory = (limit?: number, refetchInterval?: number) => {
	return useQuery({
		queryKey: ["import", "history", limit],
		queryFn: () => apiClient.getImportHistory(limit),
		refetchInterval: refetchInterval,
	});
};

// Native upload hook (using cookie authentication)
export const useUploadToQueue = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({
			file,
			category,
			priority,
			relativePath,
		}: {
			file: File;
			category?: string;
			priority?: number;
			relativePath?: string;
		}) => apiClient.uploadToQueue(file, category, priority, relativePath),
		onSuccess: () => {
			// Invalidate queue data to show newly uploaded files
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
		},
	});
};

export const useUploadNZBLnks = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({
			links,
			category,
			priority,
			relativePath,
		}: {
			links: string[];
			category?: string;
			priority?: number;
			relativePath?: string;
		}) => apiClient.uploadNZBLnks(links, category, priority, relativePath),
		onSuccess: () => {
			// Invalidate queue data to show newly added items
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
		},
	});
};

export const useSearchNZBByName = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: ({
			name,
			password,
			category,
			priority,
			relativePath,
		}: {
			name: string;
			password?: string;
			category?: string;
			priority?: number;
			relativePath?: string;
		}) => apiClient.searchNZBByName(name, password, category, priority, relativePath),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
		},
	});
};

export const useAddTestQueueItem = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (size: "100MB" | "1GB" | "10GB") => apiClient.addTestQueueItem(size),
		onSuccess: () => {
			// Invalidate queue data to show newly added test file
			queryClient.invalidateQueries({ queryKey: ["queue"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
		},
	});
};

export const useSystemBrowse = (path?: string) => {
	return useQuery({
		queryKey: ["system", "browse", path],
		queryFn: () => apiClient.getSystemBrowse(path),
	});
};

export const useLocalMediaLibrary = (params?: {
	type?: LocalMediaLibraryType;
	category_id?: string;
	q?: string;
	missing_only?: boolean;
	limit?: number;
	offset?: number;
}) => {
	return useQuery({
		queryKey: ["local-media", "library", params],
		queryFn: () => apiClient.getLocalMediaLibrary(params),
		staleTime: 30_000,
		refetchOnWindowFocus: false,
	});
};

export const useLocalMediaScanStatus = () => {
	return useQuery({
		queryKey: ["local-media", "scan"],
		queryFn: () => apiClient.getLocalMediaScanStatus(),
		refetchInterval: 1500,
	});
};

export const useMediaMarkerStatus = () => {
	return useQuery({
		queryKey: ["media-markers", "status"],
		queryFn: () => apiClient.getMediaMarkerStatus(),
		refetchInterval: 1500,
	});
};

export const useScanMediaMarkers = () => {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: () => apiClient.scanMediaMarkers(),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["media-markers", "status"] });
		},
	});
};

export const useStartLocalMediaScan = () => {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({
			scrapeMissingArtwork,
			artworkLibraryType,
			scanMediaMarkers,
		}: {
			scrapeMissingArtwork: boolean;
			artworkLibraryType?: LocalMediaLibraryType;
			scanMediaMarkers?: boolean;
		}) => apiClient.startLocalMediaScan(scrapeMissingArtwork, artworkLibraryType, scanMediaMarkers),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["local-media"] });
		},
	});
};

export const useRefreshLocalMediaAlbumArtwork = () => {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ albumId, force }: { albumId: string; force?: boolean }) =>
			apiClient.refreshLocalMediaAlbumArtwork(albumId, force ?? false),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["local-media", "library"] });
		},
	});
};

export const useUpdateLocalMediaAlbumArtwork = () => {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ albumId, locked }: { albumId: string; locked: boolean }) =>
			apiClient.updateLocalMediaAlbumArtwork(albumId, locked),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["local-media", "library"] });
		},
	});
};

export const useRefreshLocalMediaVideoArtwork = () => {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: ({ mediaId, force }: { mediaId: string; force?: boolean }) =>
			apiClient.refreshLocalMediaVideoArtwork(mediaId, force ?? false),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["local-media", "library"] });
		},
	});
};

export const useTestLocalMediaTMDBKey = () => {
	return useMutation({
		mutationFn: (apiKey: string) => apiClient.testLocalMediaTMDBKey(apiKey),
	});
};

export const useSystemStats = (refetchInterval = 10000) => {
	return useQuery({
		queryKey: ["system", "stats"],
		queryFn: () => apiClient.getSystemStats(),
		refetchInterval,
	});
};

export const useResetSystemStats = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (params?: {
			duration?: string;
			reset_peak?: boolean;
			reset_totals?: boolean;
			reset_history?: boolean;
			reset_queue?: boolean;
			reset_provider_errors?: boolean;
		}) => apiClient.resetSystemStats(params),
		onSuccess: () => {
			// Invalidate all relevant metrics and history to show reset values
			queryClient.invalidateQueries({ queryKey: ["system", "pool", "metrics"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "stats"] });
			queryClient.invalidateQueries({ queryKey: ["queue", "history"] });
			queryClient.invalidateQueries({ queryKey: ["import", "history"] });
		},
	});
};

// ARR Webhook Registration hook
export const useRegisterArrsWebhooks = () => {
	return useMutation({
		mutationFn: () => apiClient.registerArrsWebhooks(),
	});
};

// ARR Download Client Registration hook
export const useRegisterArrsDownloadClients = () => {
	return useMutation({
		mutationFn: () => apiClient.registerArrsDownloadClients(),
	});
};

// ARR Download Client Test hook
export const useTestArrsDownloadClients = () => {
	return useMutation({
		mutationFn: () => apiClient.testArrsDownloadClients(),
	});
};

// Indexer health hooks
export const useIndexerStats = () => {
	return useQuery({
		queryKey: ["system", "indexer-stats"],
		queryFn: () => apiClient.getIndexerStats(),
		refetchInterval: 10 * 1000, // Refetch every 10 seconds
	});
};

export const useCleanupIndexerStats = () => {
	const queryClient = useQueryClient();

	return useMutation({
		mutationFn: (params: { hours?: number; indexer?: string }) =>
			apiClient.cleanupIndexerStats(params),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["system", "indexer-stats"] });
		},
	});
};
