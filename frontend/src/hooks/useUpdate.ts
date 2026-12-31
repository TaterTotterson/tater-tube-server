import { useMutation, useQuery } from "@tanstack/react-query";
import { apiClient } from "../api/client";
import type { UpdateChannel } from "../types/update";

export function useUpdateStatus(channel: UpdateChannel, enabled: boolean) {
	return useQuery({
		queryKey: ["system", "update", "status", channel],
		queryFn: () => apiClient.checkUpdateStatus(channel),
		enabled,
		staleTime: 5 * 60 * 1000,
		refetchInterval: enabled ? 60 * 60 * 1000 : false,
	});
}

export function useApplyUpdate() {
	return useMutation({
		mutationFn: ({ channel, force }: { channel: UpdateChannel; force?: boolean }) =>
			apiClient.applyUpdate(channel, force),
	});
}
