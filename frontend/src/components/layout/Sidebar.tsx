import {
	Activity,
	ChevronsLeft,
	ChevronsRight,
	ClipboardList,
	FolderOpen,
	Home,
	ScrollText,
	Settings,
	ShieldAlert,
	Tv,
} from "lucide-react";
import { NavLink } from "react-router-dom";
import { useAuth } from "../../hooks/useAuth";
import { UserMenu } from "../auth/UserMenu";

const cleanup = {
	name: "Library Cleanup",
	href: "/library-cleanup",
	icon: ShieldAlert,
	adminOnly: true,
};
const serverNavigation = [
	{ name: "Dashboard", href: "/", icon: Home },
	{ name: "TV Guide", href: "/tv-guide", icon: Tv },
	{ name: "Activity", href: "/queue", icon: Activity },
	cleanup,
	{ name: "Logs", href: "/logs", icon: ScrollText },
	{ name: "Configuration", href: "/config", icon: Settings, adminOnly: true },
];
const processorNavigation = [
	{ name: "Overview", href: "/", icon: Home },
	{ name: "Jobs", href: "/jobs", icon: ClipboardList },
	{ name: "Libraries", href: "/libraries", icon: FolderOpen, adminOnly: true },
	cleanup,
	{ name: "Settings", href: "/settings", icon: Settings, adminOnly: true },
];

export function Sidebar({
	collapsed,
	processor,
	onToggleCollapsed,
	onNavigate,
}: {
	collapsed: boolean;
	processor: boolean;
	onToggleCollapsed: () => void;
	onNavigate: () => void;
}) {
	const { user, loginRequired } = useAuth();
	const visible = (processor ? processorNavigation : serverNavigation).filter(
		(item) => !("adminOnly" in item && item.adminOnly) || !loginRequired || user?.is_admin,
	);
	return (
		<aside
			className={`workspace-rail flex min-h-full flex-col ${collapsed ? "workspace-rail-collapsed" : ""}`}
		>
			<nav className="space-y-1" aria-label="Main navigation">
				{visible.map(({ name, href, icon: Icon }) => (
					<NavLink
						key={href}
						to={href}
						end={href === "/"}
						onClick={onNavigate}
						title={collapsed ? name : undefined}
						className="workspace-nav-link"
					>
						<Icon className="h-[18px] w-[18px] shrink-0" aria-hidden="true" />
						<span className="workspace-nav-label">{name}</span>
					</NavLink>
				))}
			</nav>
			<div className="mt-auto pt-5">
				<UserMenu compact={collapsed} />
				<button
					type="button"
					className="workspace-nav-link w-full hidden xl:flex"
					onClick={onToggleCollapsed}
					aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
					title={collapsed ? "Expand navigation" : "Collapse navigation"}
				>
					{collapsed ? <ChevronsRight size={18} /> : <ChevronsLeft size={18} />}
					<span className="workspace-nav-label">Collapse</span>
				</button>
			</div>
		</aside>
	);
}
