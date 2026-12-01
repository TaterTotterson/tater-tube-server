import { Menu } from "lucide-react";
import { useState } from "react";
import { Link, Outlet } from "react-router-dom";
import type { Workspace } from "../../types/processing";
import { Sidebar } from "./Sidebar";

export function Layout({ workspace }: { workspace: Workspace }) {
	const [navigationOpen, setNavigationOpen] = useState(false);
	const [sidebarCollapsed, setSidebarCollapsed] = useState(
		() => window.localStorage.getItem("tater-sidebar-collapsed") === "true",
	);

	const toggleSidebar = () => {
		setSidebarCollapsed((current) => {
			const next = !current;
			window.localStorage.setItem("tater-sidebar-collapsed", String(next));
			return next;
		});
	};

	return (
		<div className="workspace-shell min-h-screen">
			<header className="workspace-topbar">
				<button
					type="button"
					className="workspace-menu-button btn btn-sm btn-square btn-ghost xl:hidden"
					aria-label={navigationOpen ? "Close navigation" : "Open navigation"}
					aria-expanded={navigationOpen}
					aria-controls="workspace-navigation"
					onClick={() => setNavigationOpen(!navigationOpen)}
				>
					<Menu className="h-5 w-5" />
				</button>
				<Link to="/" className="workspace-brand" onClick={() => setNavigationOpen(false)}>
					<img src="/tater-brand.webp" alt="Tater" width={112} height={56} />
					<span className="workspace-brand-identity">
						<span className="workspace-brand-name">
							Tater Tube {workspace.role === "processor" ? "Processor" : "Server"}
						</span>
						<span className="workspace-brand-caption">
							<span className="hidden sm:inline">{window.location.hostname}</span>
							<span className="workspace-version">{workspace.version || __APP_VERSION__}</span>
						</span>
					</span>
				</Link>
			</header>
			<div className="drawer xl:drawer-open">
				<input
					id="sidebar-toggle"
					type="checkbox"
					className="drawer-toggle"
					aria-label="Toggle navigation"
					checked={navigationOpen}
					tabIndex={-1}
					onChange={(event) => setNavigationOpen(event.target.checked)}
				/>
				<div className="drawer-content min-w-0">
					<main className="workspace-main min-w-0">
						<Outlet />
					</main>
				</div>
				<div id="workspace-navigation" className="drawer-side z-40">
					<label
						htmlFor="sidebar-toggle"
						aria-label="Close navigation"
						className="drawer-overlay"
					/>
					<Sidebar
						processor={workspace.role === "processor"}
						collapsed={sidebarCollapsed}
						onToggleCollapsed={toggleSidebar}
						onNavigate={() => setNavigationOpen(false)}
					/>
				</div>
			</div>
		</div>
	);
}
