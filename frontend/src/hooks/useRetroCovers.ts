import { useQuery } from "@tanstack/react-query";
import { apiClient } from "../api/client";

export const retroCoverKey = ["retro-covers"];

export function useRetroCovers() {
	const query = useQuery({
		queryKey: retroCoverKey,
		queryFn: () => apiClient.retroCovers(),
		refetchInterval: 5000,
	});
	const data = query.data;
	const stats = Object.values(data?.libraries ?? {});
	const ready = stats.reduce((sum, row) => sum + row.ready, 0);
	const total = stats.reduce((sum, row) => sum + row.total, 0);
	const progress = `${ready.toLocaleString()} of ${total.toLocaleString()} covers ready`;
	function status() {
		if (!data?.enabled) return ["off", "Make pixel covers for Retro"];
		if (!total) return ["idle", "Scan a media or game library to get started."];
		if (ready === total) return ["completed", "All covers are ready."];
		if (data.paused) return ["paused", "Paused during playback"];
		if (!data.connected) return ["waiting", "Waiting for Tater Tube Core"];
		if (data.current) return ["running", `Drawing “${data.current}”`];
		if (data.writeError) return ["waiting", "Check library write access"];
		if (data.failures === total - ready) return ["waiting", "Waiting to retry"];
		if (!data.edit) return ["waiting", "Edit is unavailable for existing artwork"];
		return ["waiting", "Waiting for the next render slot"];
	}
	const [state, detail] = status();
	return { query, total, progress, state, detail };
}
