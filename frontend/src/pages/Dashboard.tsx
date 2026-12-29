import { ConfigMiniTabs } from "../components/config/ConfigMiniTabs";
import { usePageTab } from "../hooks/usePageTab";
import {
	streamsByPlayer,
	playingTitle,
	dashboardPoster,
	dashboardPreview,
} from "../components/playback/nowPlaying";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { apiClient } from "../api/client";
import { ProcessingNodes } from "../components/processing/ProcessingNodes";
import { WorkspaceHeading, WorkspaceMetric, WorkspacePanel } from "../components/ui/WorkspacePanel";
import { useAuth } from "../hooks/useAuth";
import { useLibraryCleanup, useLibraryTotals, useGameLibrary } from "../hooks/useWorkspace";
import {
	Activity,
	ArrowRight,
	ChevronRight,
	Film,
	FolderPlus,
	Gamepad2,
	Music,
	Plus,
	Play,
	MonitorSmartphone,
	FolderOpen,
	CircleCheck,
	Cpu,
	Database,
	Gauge,
	HardDrive,
	List,
	Radio,
	Server,
	ShieldAlert,
	Tv,
	Users,
	Zap,
} from "lucide-react";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { PlaybackProcessingBadges } from "../components/playback/PlaybackProcessingBadges";
import { LocalMediaScanProgress } from "../components/system/LocalMediaScanProgress";
import {
	useActiveGames,
	useActiveStreams,
	useLocalMediaScanStatus,
	usePoolMetrics,
	useQueueStats,
	useStreamHistory,
	useSystemStats,
} from "../hooks/useApi";
import { useConfig, useTranscodingStatus } from "../hooks/useConfig";
import type { ActiveGame, ActiveStream, HealthStats, SystemInfo } from "../types/api";

function formatBytes(value?: number) {
	if (!value || value <= 0) return "0 B";
	const units = ["B", "KB", "MB", "GB", "TB"];
	const exponent = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
	const amount = value / 1024 ** exponent;
	return `${amount.toFixed(amount >= 10 || exponent === 0 ? 0 : 1)} ${units[exponent]}`;
}

function formatRate(value?: number) {
	return `${formatBytes(value)}/s`;
}

function fileLabel(path: string) {
	const parts = path.split(/[\\/]/).filter(Boolean);
	return parts.at(-1) || path || "Unknown stream";
}

function timeAgo(value?: string) {
	if (!value) return "never";
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return "unknown";
	const seconds = Math.max(0, Math.floor((Date.now() - date.getTime()) / 1000));
	if (seconds < 60) return "<1m ago";
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `${minutes}m ago`;
	const hours = Math.floor(minutes / 60);
	if (hours < 24) return `${hours}h ago`;
	return `${Math.floor(hours / 24)}d ago`;
}

function streamActivityTime(stream?: ActiveStream) {
	return stream?.last_activity || stream?.started_at;
}

function playerNameKey(value?: string) {
	return (value || "").trim().replace(/\s+/g, " ").toLowerCase();
}

function isOnline(lastSeenAt?: string) {
	if (!lastSeenAt) return false;
	const age = Date.now() - new Date(lastSeenAt).getTime();
	return Number.isFinite(age) && age >= 0 && age < 5 * 60 * 1000;
}

function formatDuration(seconds?: number) {
	if (!Number.isFinite(seconds) || !seconds || seconds <= 0) return "00:00";
	const totalSeconds = Math.max(0, Math.floor(seconds));
	const hours = Math.floor(totalSeconds / 3600);
	const minutes = Math.floor((totalSeconds % 3600) / 60);
	const secs = totalSeconds % 60;
	if (hours > 0) {
		return `${hours}:${String(minutes).padStart(2, "0")}:${String(secs).padStart(2, "0")}`;
	}
	return `${minutes}:${String(secs).padStart(2, "0")}`;
}

function streamPlaybackPosition(stream: ActiveStream): number {
	if (
		Number.isFinite(stream.playback_position_seconds) &&
		(stream.playback_position_seconds > 0 ||
			(stream.playback_position_seconds === 0 && stream.seek_preview))
	) {
		return stream.playback_position_seconds;
	}
	const started = new Date(stream.started_at);
	if (!Number.isNaN(started.getTime())) {
		return Math.max(0, (Date.now() - started.getTime()) / 1000);
	}
	return 0;
}

function streamPlaybackDuration(stream: ActiveStream): number {
	const duration = stream.media_duration_seconds ?? 0;
	if (Number.isFinite(duration) && duration > 0) {
		return duration;
	}
	return 0;
}

function streamProgress(stream: ActiveStream): number | undefined {
	const duration = streamPlaybackDuration(stream);
	if (duration <= 0) return undefined;
	return Math.max(0, Math.min(100, (streamPlaybackPosition(stream) / duration) * 100));
}

function hardwareName(value?: string) {
	switch (value) {
		case "vaapi":
			return "VAAPI";
		case "qsv":
			return "Quick Sync";
		case "nvenc":
			return "NVENC";
		case "videotoolbox":
			return "VideoToolbox";
		case "v4l2m2m":
			return "V4L2 M2M";
		default:
			return "Hardware";
	}
}

function hardwareSettingName(value?: string) {
	if (!value || value === "none") return "Software x264";
	if (value === "auto") return "Auto";
	return hardwareName(value);
}

function playbackMode(stream?: ActiveStream) {
	if (!stream) {
		return null;
	}
	const videoMode = stream.video_mode || (stream.transcoded ? "transcode" : "direct");
	const audioMode = stream.audio_mode || (stream.transcoded ? "transcode" : "direct");
	const audioCodec = String(stream.audio_codec || "aac").toUpperCase();
	const audioChannels =
		stream.audio_channels === 6
			? " 5.1"
			: stream.audio_channels === 8
				? " 7.1"
				: stream.audio_channels === 2
					? " Stereo"
					: "";
	const rangeNames: Record<string, string> = {
		dolby_vision: "Dolby Vision",
		hdr10plus: "HDR10+",
		hdr10: "HDR10",
		hlg: "HLG",
		sdr: "SDR",
	};
	const sourceRange = String(stream.source_video_range || "");
	const outputRange = String(stream.output_video_range || sourceRange);
	let rangeDetail = "";
	if (sourceRange && (sourceRange !== "sdr" || outputRange !== sourceRange)) {
		rangeDetail = rangeNames[sourceRange] || sourceRange.toUpperCase();
		if (outputRange && outputRange !== sourceRange) {
			rangeDetail += ` → ${rangeNames[outputRange] || outputRange.toUpperCase()}`;
		}
		if (stream.tone_mapped) rangeDetail += " Tone Map";
	}
	const withRange = (detail: string) => (rangeDetail ? `${rangeDetail} • ${detail}` : detail);
	if (videoMode === "direct" && audioMode === "transcode") {
		return {
			label: "Audio Transcode",
			className: "badge-warning",
			detail: withRange(`Video: Direct • Audio: Transcoding (${audioCodec}${audioChannels})`),
		};
	}
	if (videoMode === "direct") {
		const directAudio =
			audioMode === "bitstream"
				? `Audio: Bitstream (${audioCodec})`
				: `Audio: Direct (${audioCodec})`;
		return {
			label: stream.transcoded ? "Remux" : "Direct",
			className: "badge-outline",
			detail: withRange(`Video: Direct • ${directAudio}`),
		};
	}
	if (!stream.transcoded) {
		const directAudio =
			audioMode === "bitstream" ? `Audio: Bitstream (${audioCodec})` : "Audio: Direct";
		return {
			label: "Direct",
			className: "badge-outline",
			detail: withRange(`Video: Direct • ${directAudio}`),
		};
	}
	const audioDetail =
		audioMode === "transcode"
			? `Transcoding (${audioCodec}${audioChannels})`
			: audioMode === "bitstream"
				? `Bitstream (${audioCodec})`
				: `Direct (${audioCodec})`;
	const trackDetail = withRange(`Video: Transcoding • Audio: ${audioDetail}`);
	if (stream.hardware_active) {
		return {
			label: `HW ${hardwareName(stream.hardware_acceleration)}`,
			className: "badge-success",
			detail: `${trackDetail} • ${stream.video_codec || stream.hardware_device || "hardware"}`,
		};
	}
	return {
		label: "SW Transcode",
		className: "badge-warning",
		detail: `${trackDetail} • ${stream.transcode_name || stream.video_codec || "software"}`,
	};
}

function StatTile({
	icon: Icon,
	label,
	value,
	detail,
}: {
	icon: typeof Tv;
	label: string;
	value: string;
	detail: string;
}) {
	return (
		<div className="rounded-xl border border-base-300 bg-base-200/70 p-4 shadow-sm">
			<div className="flex items-start gap-3">
				<div className="rounded-md bg-primary/15 p-2">
					<Icon className="h-5 w-5 text-primary" />
				</div>
				<div className="min-w-0">
					<div className="text-base-content/50 text-xs uppercase tracking-widest">{label}</div>
					<div className="mt-1 truncate font-vcr text-primary text-xl">{value}</div>
					<div className="mt-1 break-words text-base-content/60 text-sm leading-snug">{detail}</div>
				</div>
			</div>
		</div>
	);
}

function Panel({
	title,
	icon: Icon,
	children,
}: {
	title: string;
	icon: typeof Tv;
	children: ReactNode;
}) {
	return (
		<section className="workspace-panel min-w-0 overflow-hidden">
			<div className="mb-4 flex min-w-0 items-center gap-2">
				<Icon className="h-5 w-5 text-primary" />
				<h2 className="min-w-0 break-words font-semibold text-base-content text-lg tracking-tight">
					{title}
				</h2>
			</div>
			{children}
		</section>
	);
}

function PlaybackCard({ stream, details }: { stream: ActiveStream; details: () => void }) {
	const [failed, setFailed] = useState<string>();
	const src = dashboardPoster(stream);
	const poster = src && src !== failed ? src : undefined;
	const preview = dashboardPreview(stream);
	// Keep the original card until a frame loads. Remember misses per title
	// so a library without previews doesn't generate a request every ten seconds.
	const [frame, setFrame] = useState<{ key: string; retryAt: number }>();
	const current = frame?.key === preview?.key ? frame : undefined;
	const showPreview = preview && current?.retryAt === 0;
	const title = playingTitle(stream);
	const series = stream.series_title?.trim();
	const episode =
		series && title.startsWith(`${series} · `) ? title.slice(series.length + 3) : undefined;
	const player = stream.user_name || stream.client_ip || stream.source || "Player";
	const progress = streamProgress(stream);
	const channel =
		stream.source === "Tube TV" && stream.media_title
			? stream.file_path.replace(` - ${stream.media_title}`, "")
			: undefined;
	const mode = playbackMode(stream)?.label;
	return (
		<article
			className={`tube-landscape playing-card ${poster ? "with-poster" : ""}`}
			aria-label={`${player} · ${title}`}
		>
			{poster && <img className="playing-backdrop" src={poster} alt="" aria-hidden="true" />}
			<div className="flex items-center justify-between w-full">
				<span>
					<Radio size={14} />
					Now playing
				</span>
				<button type="button" onClick={details}>
					Details <ChevronRight size={13} />
				</button>
			</div>
			<div className={showPreview ? "playing-body with-preview" : "playing-body"}>
				{poster && (
					<img
						className="playing-cover"
						key={poster}
						src={poster}
						onError={() => setFailed(poster)}
						alt={`${title} poster`}
					/>
				)}
				<div className="playing-copy">
					<strong className="truncate" title={player}>
						{player}
					</strong>
					<h2 className="line-clamp-3" title={title}>
						{episode ? series : title}
					</h2>
					{episode && <p className="line-clamp-2">{episode}</p>}
					{channel && <p className="line-clamp-2">{channel}</p>}
					<p>
						{mode === "Direct"
							? "Direct play"
							: mode?.endsWith("Transcode")
								? "Transcoding"
								: mode || stream.status}
					</p>
					{progress !== undefined && (
						<progress value={progress} max={100} aria-label={`Playback progress for ${player}`} />
					)}
					<small>
						{formatDuration(streamPlaybackPosition(stream))}
						{progress !== undefined && ` / ${formatDuration(streamPlaybackDuration(stream))}`}
					</small>
				</div>
				{preview && (!current || current.retryAt <= Date.now()) && (
					<img
						key={preview.key}
						className="playing-preview"
						src={preview.src}
						alt={`Playback preview for ${title}`}
						onLoad={() => setFrame({ key: preview.key, retryAt: 0 })}
						onError={() => setFrame({ key: preview.key, retryAt: Date.now() + 60_000 })}
					/>
				)}
			</div>
		</article>
	);
}

function GameElapsed({ seconds, sampledAt }: { seconds: number; sampledAt: number }) {
	const [now, setNow] = useState(Date.now);
	useEffect(() => {
		const timer = window.setInterval(() => setNow(Date.now()), 1000);
		return () => window.clearInterval(timer);
	}, []);
	return <>{formatDuration(seconds + Math.max(0, Math.floor((now - sampledAt) / 1000)))} played</>;
}

function GamePlaybackCard({
	game,
	sampledAt,
	details,
}: {
	game: ActiveGame;
	sampledAt: number;
	details?: () => void;
}) {
	const [failed, setFailed] = useState<string>();
	const artwork = game.artwork_id && apiClient.activeGameArtworkURL(game.artwork_id);
	const cover = artwork && artwork !== failed ? artwork : undefined;
	return (
		<article
			className={`tube-landscape playing-card ${cover ? "with-poster" : ""}`}
			aria-label={`${game.player_name} · ${game.title}`}
		>
			{cover && <img className="playing-backdrop" src={cover} alt="" aria-hidden="true" />}
			<div className="flex w-full items-center justify-between">
				<span>
					<Gamepad2 size={14} />
					Now playing
				</span>
				{details && (
					<button type="button" onClick={details}>
						Details <ChevronRight size={13} />
					</button>
				)}
			</div>
			<div className="playing-body">
				{cover ? (
					<img
						className="playing-cover"
						src={cover}
						alt={`${game.title} cover`}
						onError={() => setFailed(cover)}
					/>
				) : (
					<span className="playing-cover playing-game-icon" aria-hidden="true">
						<Gamepad2 size={36} strokeWidth={1.5} />
					</span>
				)}
				<div className="playing-copy">
					<strong className="truncate" title={game.player_name}>
						{game.player_name}
					</strong>
					<h2 className="line-clamp-3" title={game.title}>
						{game.title}
					</h2>
					{game.system_label && <p>{game.system_label}</p>}
					<small>
						<GameElapsed seconds={game.elapsed_seconds} sampledAt={sampledAt} />
					</small>
				</div>
			</div>
		</article>
	);
}

export function Dashboard() {
	const { data: config } = useConfig();
	const { data: livePlayers } = useQuery({
		queryKey: ["dashboard", "players"],
		queryFn: () => apiClient.getTaterPlayers(),
		refetchInterval: 30_000,
	});
	const { data: localMediaScan } = useLocalMediaScanStatus();
	const { data: queueStats } = useQueueStats(10000);
	const { data: poolMetrics } = usePoolMetrics();
	const { data: activeStreamData } = useActiveStreams();
	const { data: activeGameData, dataUpdatedAt: gameSampledAt } = useActiveGames();
	const { data: streamHistoryData } = useStreamHistory();
	const { data: systemStats } = useSystemStats();
	const { data: transcoding, isPending: isTranscodingPending } = useTranscodingStatus();

	const { user, loginRequired } = useAuth();
	const manage = !loginRequired || user?.is_admin;
	const library = useLibraryTotals();
	const games = useGameLibrary(!!manage);
	const [view, setView] = usePageTab(
		["summary", "playback", "players", "health"] as const,
		"summary",
	);
	const guide = useQuery({
		queryKey: ["dashboard", "tube-tv"],
		queryFn: () => apiClient.getTubeTVGuide(),
		enabled: config?.tube_tv?.enabled !== false && !!config,
		refetchInterval: 60_000,
		select: (data) => data.channels?.length ?? 0,
	});

	const activeStreams = useMemo(
		() => streamsByPlayer(Array.isArray(activeStreamData) ? activeStreamData : []),
		[activeStreamData],
	);
	const activeGames = Array.isArray(activeGameData) ? activeGameData : [];
	const activeGameByPlayer = new Map(activeGames.map((game) => [game.player_id, game]));
	const playbackCount = activeStreams.length + activeGames.length;
	const streamHistory = Array.isArray(streamHistoryData) ? streamHistoryData : [];
	const providerMetrics = Array.isArray(poolMetrics?.providers) ? poolMetrics.providers : [];
	const configuredProviders = Array.isArray(config?.providers) ? config.providers : [];
	const systemInfo: Partial<SystemInfo> = systemStats?.system ?? {};
	const healthStats: Partial<HealthStats> = systemStats?.health ?? {};

	const players = useMemo(
		() =>
			(Array.isArray(livePlayers?.players) ? livePlayers.players : config?.players?.players ?? []).filter(
				(player) => !player.revoked_at,
			),
		[livePlayers?.players, config?.players?.players],
	);
	const onlinePlayers = players.filter((player) => isOnline(player.last_seen_at));
	const localMediaCategories = Array.isArray(config?.local_media?.categories)
		? config.local_media.categories
		: [];
	const localCategories = localMediaCategories.filter((category) => category.enabled !== false);
	const localPaths = localCategories.reduce(
		(total, category) => total + (category.paths?.length ?? 0),
		0,
	);
	const localTypeCounts = localCategories.reduce<Record<string, number>>((counts, category) => {
		const key = category.library_type || "folders";
		counts[key] = (counts[key] ?? 0) + 1;
		return counts;
	}, {});
	const activeQueueCount = queueStats
		? queueStats.total_processing +
			Math.max(
				0,
				queueStats.total_queued - queueStats.total_processing - queueStats.total_completed,
			)
		: 0;
	const providerCount = providerMetrics.length || configuredProviders.length;
	const uniquePlayerNames = useMemo(() => {
		const counts = new Map<string, number>();
		for (const player of players) {
			const key = playerNameKey(player.name);
			if (key) counts.set(key, (counts.get(key) ?? 0) + 1);
		}
		return new Set([...counts.entries()].filter(([, count]) => count === 1).map(([key]) => key));
	}, [players]);

	const streamByPlayerName = useMemo(() => {
		const map = new Map<string, ActiveStream>();
		for (const stream of activeStreams) {
			if (stream.player_id) continue;
			const key = playerNameKey(stream.user_name);
			if (key && !map.has(key)) {
				map.set(key, stream);
			}
		}
		return map;
	}, [activeStreams]);

	const streamByPlayerID = useMemo(() => {
		const map = new Map<string, ActiveStream>();
		for (const stream of activeStreams) {
			if (stream.player_id && !map.has(stream.player_id)) {
				map.set(stream.player_id, stream);
			}
		}
		return map;
	}, [activeStreams]);

	const lastStreamByPlayerName = useMemo(() => {
		const map = new Map<string, ActiveStream>();
		for (const stream of streamHistory) {
			if (stream.player_id) continue;
			const key = playerNameKey(stream.user_name);
			if (key && !map.has(key)) {
				map.set(key, stream);
			}
		}
		return map;
	}, [streamHistory]);

	const lastStreamByPlayerID = useMemo(() => {
		const map = new Map<string, ActiveStream>();
		for (const stream of streamHistory) {
			if (stream.player_id && !map.has(stream.player_id)) {
				map.set(stream.player_id, stream);
			}
		}
		return map;
	}, [streamHistory]);

	const stats = library.data?.stats;
	const needsReview =
		games.data?.folders?.filter((f) => !f.match && !games.data?.settings.mappings?.[f.path])
			.length ?? 0;
	const items = [
		{
			label: "Movies",
			count: stats?.movies,
			icon: Film,
			tone: "",
			to: "/config/local_media?type=movies",
		},
		{
			label: "TV shows",
			count: stats?.shows,
			icon: Tv,
			tone: "blue",
			to: "/config/local_media?type=tv",
		},
		{
			label: "Music tracks",
			count: stats?.songs,
			icon: Music,
			tone: "purple",
			to: "/config/local_media?type=music",
		},
		...(manage
			? [
					{
						label: "Games",
						count: games.data?.games,
						icon: Gamepad2,
						tone: "green",
						to: "/config/game_library",
					},
				]
			: []),
	];
	const events = [
		...streamHistory.map((row) => ({
			when: row.source === "Game" ? row.last_activity || row.started_at : row.started_at,
			icon: row.source === "Game" ? Gamepad2 : Play,
			title: playingTitle(row),
			subtitle: row.source === "Game"
				? `${row.user_name || "Player"} · Played ${formatDuration(row.played_seconds)}`
				: row.user_name || row.source || "Playback",
			to: "/queue",
		})),
		{
			when: library.data?.generated_at,
			icon: FolderOpen,
			title: "Media library scanned",
			subtitle: `${stats?.files.toLocaleString()} ${stats?.files === 1 ? "file" : "files"} indexed`,
			to: manage ? "/config/local_media" : "",
		},
		...(manage
			? [
					{
						when: games.data?.scanned,
						icon: Gamepad2,
						title: "Game library scanned",
						subtitle: `${games.data?.games.toLocaleString()} ${games.data?.games === 1 ? "game" : "games"}`,
						to: "/config/game_library",
					},
					...players.map((player) => ({
						when: player.created_at,
						icon: MonitorSmartphone,
						title: player.name || "Tater Tube player",
						subtitle: "Player paired",
						to: "/config/players",
					})),
				]
			: []),
	]
		.filter((e) => e.when && Date.parse(e.when) > 0)
		.sort((a, b) => Date.parse(b.when ?? "") - Date.parse(a.when ?? ""))
		.slice(0, 4);
	const notice = needsReview
		? {
				title: `${needsReview} game folder${needsReview === 1 ? " needs" : "s need"} a system`,
				detail: "Match folders so their games appear in Game Center.",
				action: "Review folders",
				to: "/config/game_library?review=1",
			}
		: !localPaths
			? {
					title: "Add your first media library",
					detail: "Point The Tube at your movies, TV shows or music.",
					action: "Setup guide",
					to: "/setup",
				}
			: !config?.local_media?.enabled
				? {
						title: "Media sharing is off",
						detail: "Turn on sharing to make these libraries available to players.",
						action: "Review libraries",
						to: "/config/local_media",
					}
				: !games.data?.settings.root
					? {
							title: "Bring your games to Game Center",
							detail: "Choose a ROM folder to share with paired players.",
							action: "Set up games",
							to: "/config/game_library",
						}
					: !players.length
						? {
								title: "Connect your first player",
								detail: "Use a pairing code to access this server on your device.",
								action: "View players",
								to: "/config/players",
							}
						: null;
	return (
		<div className="space-y-5">
			<WorkspaceHeading title="Overview">
				{manage && (
					<div className="tube-actions">
						<Link className="btn" to="/config/local_media?add=1">
							<FolderPlus size={16} />
							Add library
						</Link>
						<Link className="btn btn-primary" to="/config/players?pair=1">
							<Plus size={17} />
							Pair player
						</Link>
					</div>
				)}
			</WorkspaceHeading>
			<ConfigMiniTabs
				label="Overview sections"
				tabs={[
					{ id: "summary", label: "At a glance" },
					{ id: "playback", label: "Playback", count: playbackCount },
					{ id: "players", label: "Player status" },
					{ id: "health", label: "Server health" },
				]}
				activeTab={view}
				onChange={setView}
			/>
			{view === "summary" && (
				<>
					<div className={playbackCount > 1 ? "space-y-5" : "tube-overview"}>
						{playbackCount ? (
							<div className="playing-grid">
								{activeStreams.map((stream) => (
									<PlaybackCard
										key={stream.id}
										stream={stream}
										details={() => setView("playback")}
									/>
								))}
								{activeGames.map((game) => (
									<GamePlaybackCard
										key={`game:${game.player_id}:${game.session_id}`}
										game={game}
										sampledAt={gameSampledAt}
										details={() => setView("playback")}
									/>
								))}
							</div>
						) : (
							<section className="tube-landscape tube-standby">
								<div className="flex items-center justify-between w-full">
									<span>
										<Radio size={14} />
										Standby
									</span>
									<button type="button" onClick={() => setView("health")}>
										Server health <ChevronRight size={13} />
									</button>
								</div>
								<img className="tube-standby-logo" src="/tater-tube-logo.png" alt="Tater Tube" />
								<h2>Nothing playing</h2>
								<p>
									{players.length
										? `${onlinePlayers.length} of ${players.length} ${players.length === 1 ? "player" : "players"} online`
										: "Start playback on a player to see it here."}
								</p>
							</section>
						)}
						<WorkspacePanel
							title="Your library"
							className="tube-directory"
							action={
								manage && (
									<Link className="tube-link" to="/config/local_media">
										Manage <ArrowRight size={14} />
									</Link>
								)
							}
						>
							{items.map(({ label, count, icon: Icon, tone, to }) => {
								const contents = (
									<>
										<span className={`tube-symbol ${tone}`}>
											<Icon />
										</span>
										<span className="flex-1">{label}</span>
										<strong className="tabular-nums">{count?.toLocaleString() ?? "—"}</strong>
									</>
								);
								return manage ? (
									<Link className="tube-item" to={to} key={to}>
										{contents}
										<ChevronRight size={15} />
									</Link>
								) : (
									<div className="tube-item" key={to}>
										{contents}
									</div>
								);
							})}
						</WorkspacePanel>
					</div>
					{manage && config && games.data && notice && (
						<section className="tube-notice">
							<span className="tube-symbol">
								{notice.to === "/setup" || notice.to === "/config/local_media" ? (
									<FolderPlus />
								) : notice.to.includes("players") ? (
									<MonitorSmartphone />
								) : (
									<Gamepad2 />
								)}
							</span>
							<div className="min-w-0 flex-1">
								<strong>{notice.title}</strong>
								<p className="tube-muted">{notice.detail}</p>
							</div>
							<Link className="btn btn-sm" to={notice.to}>
								{notice.action}
								<ArrowRight size={14} />
							</Link>
						</section>
					)}
					{localMediaScan?.running && <LocalMediaScanProgress status={localMediaScan} compact />}
					<WorkspacePanel
						title="Recent activity"
						className="tube-directory"
						action={
							<Link className="tube-link" to="/queue">
								View queue <ArrowRight size={14} />
							</Link>
						}
					>
						{events.map(({ title, subtitle, icon: Icon, to, when }, index) => {
							const content = (
								<>
									<span className="tube-symbol">
										<Icon />
									</span>
									<span className="flex-1">
										<strong className="line-clamp-1">{title}</strong>
										<small>{subtitle}</small>
									</span>
									<small className="text-right">
										{new Date(when ?? "").toLocaleString(undefined, {
											month: "short",
											day: "numeric",
											hour: "numeric",
											minute: "2-digit",
										})}
									</small>
								</>
							);
							return to ? (
								<Link className="tube-item" key={`${when}-${index}`} to={to}>
									{content}
								</Link>
							) : (
								<div key={when} className="tube-item">
									{content}
								</div>
							);
						})}
						{!events.length && (
							<div className="tube-item tube-muted">
								<CircleCheck size={18} />
								Playback and library scans will appear here.
							</div>
						)}
					</WorkspacePanel>
				</>
			)}
			{view === "playback" && (
				<>
					<section className="min-w-0">
						<Panel title="Active Playback" icon={Gauge}>
							<div className="space-y-3">
								{activeGames.length > 0 && (
									<div className="playing-grid">
										{activeGames.map((game) => (
											<GamePlaybackCard
												key={`${game.player_id}:${game.session_id}`}
												game={game}
												sampledAt={gameSampledAt}
											/>
										))}
									</div>
								)}
								{activeStreams.length > 0 ? (
									activeStreams.map((stream) => {
										const mode = playbackMode(stream);
										const playbackPosition = streamPlaybackPosition(stream);
										const playbackDuration = streamPlaybackDuration(stream);
										const playbackProgress = streamProgress(stream);
										return (
											<div
												key={stream.id}
												className="min-w-0 overflow-hidden rounded-md border border-base-300 bg-base-100/70 p-3"
											>
												<div className="flex min-w-0 flex-col gap-2 sm:flex-row sm:items-start sm:justify-between sm:gap-3">
													<div className="min-w-0 flex-1">
														<div className="dashboard-line-clamp font-semibold">
															{playingTitle(stream)}
														</div>
														<div className="dashboard-line-clamp text-base-content/60 text-sm">
															{stream.user_name || stream.source || "Unknown player"} -{" "}
															{formatRate(stream.bytes_per_second || stream.download_speed)}
														</div>
													</div>
													<div className="flex min-w-0 flex-wrap gap-2 sm:justify-end">
														<PlaybackProcessingBadges stream={stream} includeBuffer />
														<span className="badge badge-primary">
															{stream.status || "Streaming"}
														</span>
													</div>
												</div>
												{mode?.detail && (
													<div className="dashboard-line-clamp mt-2 text-base-content/50 text-xs">
														{mode.detail}
													</div>
												)}
												<progress
													className="progress progress-primary mt-3 h-2 w-full"
													value={playbackProgress}
													max={100}
												/>
												<div className="mt-2 flex justify-between text-base-content/50 text-xs">
													<span>Playback {formatDuration(playbackPosition)}</span>
													<span>
														{playbackDuration > 0
															? `/ ${formatDuration(playbackDuration)}`
															: "elapsed"}
													</span>
												</div>
											</div>
										);
									})
								) : activeGames.length === 0 && (
									<div className="rounded-md border border-base-300 border-dashed p-4 text-base-content/60 text-sm">
										Nothing playing.
									</div>
								)}
							</div>
						</Panel>
					</section>
				</>
			)}
			{view === "health" && (
				<>
					<div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
						<WorkspaceMetric
							label="Active streams"
							icon={Activity}
							value={String(activeStreams.length)}
							featured
						/>
						<WorkspaceMetric
							label="Local media"
							icon={HardDrive}
							value={library.data?.stats.files.toLocaleString() ?? "—"}
							detail={`${localCategories.length} libraries`}
						/>
						<WorkspaceMetric
							label="Tube TV channels"
							icon={Tv}
							value={
								config?.tube_tv?.enabled === false ? "Off" : (guide.data?.toLocaleString() ?? "—")
							}
						/>
						<WorkspaceMetric
							label="Paired players"
							icon={Users}
							value={String(players.length)}
							detail={`${onlinePlayers.length} online`}
						/>
					</div>
					{manage && (
						<div className="grid items-start gap-4 lg:grid-cols-2">
							<ProcessingNodes />
							<LibraryCleanupSummary />
						</div>
					)}

					<section className="grid gap-4 xl:grid-cols-3">
						<Panel title="Server Specs" icon={Server}>
							<div className="grid gap-3 sm:grid-cols-2">
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">Host</div>
									<div className="truncate font-semibold">{systemInfo.hostname || "unknown"}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Runtime
									</div>
									<div className="font-semibold">
										{systemInfo.os || "?"}/{systemInfo.arch || "?"}
									</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">CPU</div>
									<div className="font-semibold">{systemInfo.cpus ?? 0} cores</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Memory
									</div>
									<div className="font-semibold">{formatBytes(systemInfo.mem_sys)} reserved</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Version
									</div>
									<div className="truncate font-semibold">{systemInfo.version || "dev"}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Uptime
									</div>
									<div className="truncate font-semibold">{systemInfo.uptime || "unknown"}</div>
								</div>
							</div>
						</Panel>

						<Panel title="Transcoding" icon={Cpu}>
							<div className="flex items-start justify-between gap-3">
								<div className="min-w-0">
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Configured encoder
									</div>
									<div className="font-semibold">
										{transcoding
											? hardwareSettingName(transcoding.current)
											: isTranscodingPending
												? "Loading"
												: "Unavailable"}
									</div>
									{transcoding && (
										<div className="break-words text-base-content/60 text-sm">
											{transcoding.current_device || transcoding.ffmpeg_path}
										</div>
									)}
								</div>
								{transcoding && (
									<div
										className={`badge shrink-0 ${transcoding.ffmpeg_available ? "badge-success" : "badge-warning"}`}
									>
										{transcoding.ffmpeg_available ? "FFmpeg found" : "No FFmpeg"}
									</div>
								)}
							</div>
						</Panel>

						<Panel title="Local Library" icon={HardDrive}>
							<div className="grid gap-3 sm:grid-cols-3 xl:grid-cols-1 2xl:grid-cols-3">
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Status
									</div>
									<div className="font-semibold">
										{config?.local_media?.enabled ? "Enabled" : "Disabled"}
									</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Categories
									</div>
									<div className="font-semibold">{localCategories.length}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Folders
									</div>
									<div className="font-semibold">{localPaths}</div>
								</div>
							</div>
							<div className="mt-4 flex flex-wrap gap-2">
								{Object.entries(localTypeCounts).length > 0 ? (
									Object.entries(localTypeCounts).map(([type, count]) => (
										<span key={type} className="badge badge-outline">
											{type}: {count}
										</span>
									))
								) : (
									<span className="text-base-content/60 text-sm">
										No local media categories configured.
									</span>
								)}
							</div>
						</Panel>
					</section>

					<section className="grid gap-4 md:grid-cols-2">
						<Panel title="Provider Load" icon={Database}>
							<div className="space-y-3">
								{providerMetrics.length ? (
									providerMetrics.map((provider) => (
										<div
											key={provider.id || provider.name}
											className="flex items-center justify-between gap-3"
										>
											<div className="min-w-0">
												<div className="truncate font-semibold">
													{provider.name || provider.host}
												</div>
												<div className="text-base-content/60 text-sm">
													{formatBytes(provider.byte_count_24h)} today
												</div>
											</div>
											<span
												className={`badge ${provider.state === "connected" ? "badge-success" : "badge-warning"}`}
											>
												{provider.state || "unknown"}
											</span>
										</div>
									))
								) : (
									<div className="text-base-content/60 text-sm">No provider metrics available.</div>
								)}
							</div>
						</Panel>

						<Panel title="Health" icon={Zap}>
							<div className="grid gap-3 sm:grid-cols-2">
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Healthy
									</div>
									<div className="font-semibold">{healthStats.healthy ?? 0}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Checking
									</div>
									<div className="font-semibold">{healthStats.checking ?? 0}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Degraded
									</div>
									<div className="font-semibold">{healthStats.degraded ?? 0}</div>
								</div>
								<div>
									<div className="text-base-content/50 text-xs uppercase tracking-widest">
										Corrupted
									</div>
									<div className="font-semibold">{healthStats.corrupted ?? 0}</div>
								</div>
							</div>
						</Panel>
					</section>

					<section className="space-y-3">
						<div className="flex items-center gap-2">
							<Activity className="h-4 w-4 text-primary" />
							<h2 className="font-semibold text-base-content text-lg tracking-tight">
								System Summary
							</h2>
						</div>
						<div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
							<StatTile
								icon={Users}
								label="Players Online"
								value={`${onlinePlayers.length}/${players.length}`}
								detail="paired players seen in the last five minutes"
							/>
							<StatTile
								icon={Activity}
								label="Now Playing"
								value={String(playbackCount)}
								detail={`${formatRate(poolMetrics?.download_speed_bytes_per_sec)} current server pull`}
							/>
							<StatTile
								icon={Radio}
								label="NNTP Providers"
								value={String(providerCount)}
								detail={`${providerMetrics.filter((provider) => provider.state === "connected").length} connected`}
							/>
							<StatTile
								icon={List}
								label="Queue"
								value={`${activeQueueCount} active`}
								detail={`${queueStats?.total_failed ?? 0} failed items`}
							/>
						</div>
					</section>
				</>
			)}
			{view === "players" && (
				<section className="min-w-0">
					<Panel title="Tater Tube Players" icon={Tv}>
						<div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
							{players.length > 0 ? (
								players.map((player) => {
									const playerKey = playerNameKey(player.name);
									const canUseLegacyName = uniquePlayerNames.has(playerKey);
									const stream =
										streamByPlayerID.get(player.id) ||
										(canUseLegacyName ? streamByPlayerName.get(playerKey) : undefined);
									const lastStream =
										lastStreamByPlayerID.get(player.id) ||
										(canUseLegacyName ? lastStreamByPlayerName.get(playerKey) : undefined);
									const mode = playbackMode(stream);
								const game = activeGameByPlayer.get(player.id);
								const playing = Boolean(game || stream);
								const playerOnline = playing || isOnline(player.last_seen_at);
									return (
										<div
											key={player.id}
											className="min-w-0 overflow-hidden rounded-lg border border-base-300 bg-base-100/70 p-4"
										>
											<div className="flex min-w-0 items-start justify-between gap-3">
												<div className="min-w-0 flex-1">
													<div className="dashboard-line-clamp font-semibold">
														{player.name || "Tater Tube Player"}
													</div>
													<div className="mt-0.5 text-base-content/45 text-xs uppercase tracking-wide">
														Device {player.id.slice(0, 8)}
													</div>
													<div className="mt-1 text-base-content/60 text-sm">
														Last seen {timeAgo(player.last_seen_at)}
													</div>
												</div>
												<span
												className={`badge ${playing ? "badge-primary" : playerOnline ? "badge-success" : "badge-ghost"}`}
												>
												{playing ? "Playing" : playerOnline ? "Online" : "Idle"}
												</span>
											</div>
											<div className="mt-3 border-base-300 border-t pt-3 text-base-content/70 text-sm">
											{game ? (
												<div className="min-w-0">
													<div className="dashboard-line-clamp">Playing {game.title}</div>
													<div className="mt-1 text-base-content/50 text-xs">
														<GameElapsed seconds={game.elapsed_seconds} sampledAt={gameSampledAt} />
													</div>
												</div>
											) : stream ? (
													<div className="flex min-w-0 flex-wrap items-center gap-2">
														<span className="dashboard-line-clamp min-w-0 flex-1">
															Playing {playingTitle(stream)}
														</span>
														<PlaybackProcessingBadges stream={stream} compact />
													</div>
												) : lastStream ? (
													<div className="min-w-0">
														<div className="dashboard-line-clamp">
															Last played {fileLabel(lastStream.file_path)}
														</div>
														<div className="mt-1 text-base-content/50 text-xs">
															Finished {timeAgo(streamActivityTime(lastStream))}
														</div>
													</div>
												) : (
														player.app ? `${player.app} is running` : "No playback yet"
												)}
											{!game && mode?.detail && (
													<div className="dashboard-line-clamp mt-1 text-base-content/50 text-xs">
														{mode.detail}
													</div>
												)}
											</div>
										</div>
									);
								})
							) : (
								<div className="rounded-md border border-base-300 border-dashed p-4 text-base-content/60 text-sm md:col-span-2 2xl:col-span-3">
									No paired Tater Tube players yet.
								</div>
							)}
						</div>
					</Panel>
				</section>
			)}
		</div>
	);
}

function LibraryCleanupSummary() {
	const findings = useLibraryCleanup("review", "", 0, 1);
	const count = findings.data?.review;
	return (
		<WorkspacePanel
			title="Library Cleanup"
			icon={ShieldAlert}
			action={
				<Link to="/library-cleanup" className="btn btn-ghost btn-sm">
					Review files
				</Link>
			}
		>
			<p className="text-sm text-base-content/70">
				{findings.isError
					? "Could not load cleanup findings."
					: count === undefined
						? "Checking findings…"
						: count > 0
							? `${count.toLocaleString()} ${count === 1 ? "file needs" : "files need"} review.`
							: "No files need review."}
			</p>
		</WorkspacePanel>
	);
}
