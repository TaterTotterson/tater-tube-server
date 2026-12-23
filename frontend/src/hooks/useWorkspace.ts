import { useQuery } from "@tanstack/react-query";
import { apiClient } from "../api/client";

export const processingNodesKey = ["processing-nodes"] as const;
export const processorOverviewKey = ["processor-overview"] as const;
export const libraryCleanupKey = ["library-cleanup"] as const;

export function useWorkspace() {
	return useQuery({
		queryKey: ["workspace"],
		queryFn: () => apiClient.getWorkspace(),
		staleTime: Number.POSITIVE_INFINITY,
	});
}

export function useProcessingNodes() {
	return useQuery({
		queryKey: processingNodesKey,
		queryFn: () => apiClient.getProcessingNodes(),
		refetchInterval: 10_000,
	});
}

export function useProcessorOverview() {
	return useQuery({
		queryKey: processorOverviewKey,
		queryFn: () => apiClient.getProcessorOverview(),
		refetchInterval: 4_000,
	});
}

export function useLibraryCleanup(status = "review", search = "", offset = 0, limit = 30) {
	return useQuery({
		queryKey: [...libraryCleanupKey, status, search, offset, limit],
		queryFn: () => apiClient.getLibraryCleanup(status, search, offset, limit),
		refetchInterval: 15_000,
	});
}

export function useGameLibrary(enabled = true, watchCovers = false) {
	return useQuery({
		queryKey: ["game-library"],
		queryFn: () => apiClient.gameLibrary(),
		enabled,
		refetchInterval: (q) => {
			const data = q.state.data;
			if (data?.running || data?.packing?.running) return 1500;
			if (watchCovers && data?.settings.onlineCovers) {
				return data.covers?.downloading || data.covers?.active ? 1500 : 4000;
			}
			return 30_000;
		},
	});
}

export function useLibraryTotals() {
	return useQuery({
		queryKey: ["local-media", "library", { limit: 1 }],
		queryFn: () => apiClient.getLocalMediaLibrary({ limit: 1 }),
		refetchInterval: 60_000,
	});
}
