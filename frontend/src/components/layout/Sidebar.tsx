import {
	Activity,
	ArrowUpCircle,
	ChevronsLeft,
	ChevronsRight,
	ClipboardList,
	FolderOpen,
	Gamepad2,
	HardDrive,
	LayoutDashboard,
	ListVideo,
	type LucideIcon,
	MonitorSmartphone,
	ScrollText,
	Settings,
	Trash2,
	Tv,
} from "lucide-react";
import { Link, useLocation } from "react-router-dom";
import { useGameLibrary, useLibraryCleanup, useLibraryTotals } from "../../hooks/useWorkspace";
import { useUpdateStatus } from "../../hooks/useUpdate";
import { workspaceBytes } from "../ui/WorkspacePanel";

type Item = { name: string; href: string; icon: LucideIcon; admin?: boolean };
const home = { name: "Overview", href: "/", icon: LayoutDashboard };
const cleanup = { name: "Cleanup", href: "/library-cleanup", icon: Trash2, admin: true };
const libraries = { name: "Media libraries", icon: FolderOpen, admin: true };
const settings = { name: "Settings", icon: Settings, admin: true };
const server: Record<string, Item[]> = {
	Home: [
		home,
		{ name: "Players", href: "/config/players", icon: MonitorSmartphone, admin: true },
		{ name: "Tube TV", href: "/tv-guide", icon: Tv },
		{ name: "Over The Air", href: "/config/over_the_air", icon: Tv, admin: true },
	],
	Library: [
		{ ...libraries, href: "/config/local_media" },
		{ name: "Game library", href: "/config/game_library", icon: Gamepad2, admin: true },
		{ name: "YouTube", href: "/config/public_access", icon: ListVideo, admin: true },
		cleanup,
	],
	Server: [
		{ name: "Queue", href: "/queue", icon: Activity },
		{ name: "Logs", href: "/logs", icon: ScrollText },
		{ ...settings, href: "/config" },
	],
};
const worker: Record<string, Item[]> = {
	Home: [home, { name: "Jobs", href: "/jobs", icon: ClipboardList }],
	Library: [{ ...libraries, href: "/libraries", name: "Libraries" }, cleanup],
	Processor: [{ ...settings, href: "/settings" }],
};

function Count({ count = 0 }: { count?: number }) {
	return count > 0 ? (
		<span className="tube-count ml-auto" title={`${count} need review`}>
			{count}
		</span>
	) : null;
}
function GameReview() {
	const { data } = useGameLibrary();
	return (
		<Count
			count={data?.folders?.filter((f) => !f.match && !data.settings.mappings?.[f.path]).length}
		/>
	);
}
function CleanupReview() {
	const { data } = useLibraryCleanup("review", "", 0, 1);
	return <Count count={data?.review} />;
}
function ServerStatus({ version }: { version: string }) {
	const media = useLibraryTotals().data?.stats;
	const games = useGameLibrary().data;
	const update = useUpdateStatus("latest", true).data;
	const files = (media?.files ?? 0) + (games?.libraryFiles ?? 0);
	const bytes = (media?.size_bytes ?? 0) + (games?.libraryBytes ?? 0);
	const runningVersion = /^\d/.test(version) ? `v${version}` : version;
	return (
		<div className="tube-rail-status">
			{media && games && (
				<div className="tube-storage">
					<div className="flex items-center gap-2">
						<HardDrive size={16} /> Indexed library
					</div>
					<strong>{workspaceBytes(bytes)}</strong>
					<small>{files.toLocaleString()} files · media + games</small>
				</div>
			)}
			<div className="tube-server-version">Server {runningVersion}</div>
			{update?.update_available && update.latest_version && (
				<div className="tube-update-notice" role="status">
					<ArrowUpCircle size={14} aria-hidden="true" />
					<span>Update available: {update.latest_version}</span>
				</div>
			)}
		</div>
	);
}
export function Sidebar({
	processor,
	manage,
	version,
	collapsed,
	onToggleCollapsed,
}: {
	processor: boolean;
	manage: boolean;
	version: string;
	collapsed: boolean;
	onToggleCollapsed: () => void;
}) {
	const { pathname } = useLocation();

	const groups = Object.entries(processor ? worker : server)
		.map(([title, items]) => ({ title, items: items.filter((item) => manage || !item.admin) }))
		.filter((g) => g.items.length);
	const exact = groups.some((g) => g.items.some((i) => i.href === pathname));
	const active = exact
		? pathname
		: ["/config/tube_tv", "/config/tater_bumpers"].includes(pathname)
			? "/tv-guide"
			: pathname.startsWith("/config/")
				? "/config"
				: pathname;
	return (
		<>
			<aside className="workspace-rail">
				<nav aria-label="Main navigation">
					{groups.map(({ title, items }) => (
						<div key={title} className="tube-nav-group">
							<h2>{title}</h2>
							{items.map(({ name, href, icon: Icon }) => (
								<Link
									key={href}
									to={href}
									aria-current={active === href ? "page" : undefined}
									className="workspace-nav-link"
									aria-label={name}
									title={collapsed ? name : undefined}
								>
									<Icon size={17} />
									<span>{name}</span>
									{href === "/config/game_library" && <GameReview />}
									{href === "/library-cleanup" && <CleanupReview />}
								</Link>
							))}
						</div>
					))}
				</nav>
				<div className="mt-auto pt-5">
					{manage && !processor && <ServerStatus version={version} />}
					<button
						className="workspace-nav-link w-full"
						type="button"
						onClick={onToggleCollapsed}
						aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
					>
						{collapsed ? <ChevronsRight size={17} /> : <ChevronsLeft size={17} />}
						<span>Collapse</span>
					</button>
				</div>
			</aside>
			<nav className="tube-mobile" aria-label="Main navigation">
				{groups.flatMap(({ items }) =>
					items.map(({ name, href, icon: Icon }) => (
						<Link
							key={href}
							to={href}
							aria-label={name}
							aria-current={active === href ? "page" : undefined}
						>
							<Icon aria-hidden="true" size={15} />
							<span>
								{name === "Media libraries" ? "Media" : name === "Game library" ? "Games" : name}
							</span>
						</Link>
					)),
				)}
			</nav>
		</>
	);
}
