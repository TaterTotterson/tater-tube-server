type Library = "movie" | "show" | "game";
export type RetroCoverAction =
	| { retry: true }
	| { enabled: boolean }
	| { regenerate: Library | "all" };
export type RetroCoverStatus = {
	enabled: boolean;
	connected: boolean;
	edit: boolean;
	paused: boolean;
	current: string;
	failures: number;
	writeError?: string;
	libraries: Record<Library, { ready: number; total: number }> | null;
};
