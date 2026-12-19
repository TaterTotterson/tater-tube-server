import type { ActiveStream } from "../../types/api";

// The API is in last-activity order. Polling changes that order even when
// every player is still watching the same program. Leave the query cache alone.
export function streamsByPlayer(streams: readonly ActiveStream[]) {
	return [...streams].sort(
		(a, b) =>
			(a.user_name ?? "").localeCompare(b.user_name ?? "", undefined, { numeric: true }) ||
			(a.player_id ?? "").localeCompare(b.player_id ?? "") ||
			(a.client_ip ?? "").localeCompare(b.client_ip ?? "") ||
			a.file_path.localeCompare(b.file_path) ||
			a.id.localeCompare(b.id),
	);
}

export function playingTitle(stream: ActiveStream) {
	const title = stream.media_title?.trim() || stream.file_path.split(/[\\/]/).pop() || "Untitled";
	const series = stream.series_title?.trim();
	return series && !title.toLowerCase().includes(series.toLowerCase())
		? `${series} · ${title}`
		: title;
}

// Accept only opaque dashboard URLs. Never forward a player's playback token.
export function dashboardPreview(stream: ActiveStream) {
	const src = stream.seek_preview ?? "";
	const match = /^\/api\/files\/active-streams\/preview\/([a-f0-9]{24})\/\d{1,4}$/.exec(src);
	return match ? { src, key: match[1] } : undefined;
}

export function dashboardPoster(stream: ActiveStream) {
	const value = stream.poster ?? "";
	return /^\/api\/files\/active-streams\/artwork\/[a-f0-9]{24}$/.test(value) ? value : undefined;
}
