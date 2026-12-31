import { BookOpen, CircleUserRound, Moon, Sun } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, Outlet, useLocation } from "react-router-dom";
import { useAuth } from "../../hooks/useAuth";
import type { Workspace } from "../../types/processing";
import { UserMenu } from "../auth/UserMenu";
import { Sidebar } from "./Sidebar";

function ThemeButton() {
	const root = document.documentElement;
	const [light, setLight] = useState(() => getComputedStyle(root).colorScheme === "light");
	useEffect(() => {
		const observer = new MutationObserver(() =>
			setLight(getComputedStyle(root).colorScheme === "light"),
		);
		observer.observe(root, { attributes: true, attributeFilter: ["data-theme"] });
		return () => observer.disconnect();
	}, [root]);
	const title = light ? "Use dark theme" : "Use light theme";
	return (
		<button
			className="btn btn-ghost btn-square btn-sm"
			type="button"
			title={title}
			aria-label={title}
			onClick={() => {
				const theme = light ? "tater" : "tater-light";
				root.dataset.theme = theme;
				localStorage.setItem("theme", theme);
			}}
		>
			{light ? <Moon size={18} /> : <Sun size={18} />}
		</button>
	);
}

export function Layout({ workspace }: { workspace: Workspace }) {
	const processor = workspace.role === "processor";
	const { user, loginRequired } = useAuth();
	const manage = !loginRequired || !!user?.is_admin;
	const [collapsed, setCollapsed] = useState(
		() => localStorage.getItem("tater-sidebar-collapsed") === "true",
	);
	const menu = useRef<HTMLDetailsElement>(null);
	const { pathname } = useLocation();
	useEffect(() => {
		window.scrollTo({ top: 0, behavior: "instant" });
		const product = processor ? "Tater Tube Processor" : "Tater Tube Server";
		document.title = pathname === "/setup" ? `Setup guide · ${product}` : product;
		const el = menu.current;
		if (!el) return;
		el.open = false;
		const outside = (ev: PointerEvent) => {
			if (!el.contains(ev.target as Node)) el.open = false;
		};
		const key = (ev: KeyboardEvent) => {
			if (ev.key === "Escape" && el.open) {
				el.open = false;
				el.querySelector("summary")?.focus();
			}
		};
		document.addEventListener("pointerdown", outside);
		document.addEventListener("keydown", key);
		return () => {
			document.removeEventListener("pointerdown", outside);
			document.removeEventListener("keydown", key);
		};
	}, [pathname, processor]);
	const version = workspace.version || __APP_VERSION__;
	return (
		<div className={`workspace-shell ${collapsed ? "rail-compact" : ""}`}>
			<header className="workspace-topbar">
				<Link to="/" className="tube-brand">
					<img src="/tater-brand.webp" alt="Tater" width={101} height={52} />
					<span>
						<strong>Tube {processor ? "Processor" : "Server"}</strong>
						<small>
							<i className="tube-dot" />
							<span className="truncate">{window.location.hostname}</span>
						</small>
					</span>
				</Link>
				<div className="flex items-center gap-1">
					{manage && (
						<Link
							to="/setup"
							className="btn btn-sm btn-ghost"
							aria-label="Setup guide"
							title="Setup guide"
						>
							<BookOpen size={17} />
							<span className="hidden sm:inline">Setup guide</span>
						</Link>
					)}
					<ThemeButton />
					<details className="relative" ref={menu}>
						<summary
							aria-label="Account and version"
							title="Account and version"
							className="btn btn-ghost btn-sm btn-square"
						>
							<CircleUserRound size={20} />
						</summary>
						<div className="workspace-panel tube-account">
							<strong>
								{loginRequired ? (user?.is_admin ? "Administrator" : "Player") : "Local access"}
							</strong>
							<p className="tube-muted mb-2">
								Tube {processor ? "Processor" : "Server"} · {version}
							</p>
							{manage && (
								<Link
									className="workspace-nav-link"
									to={processor ? "/settings?tab=access" : "/config/auth"}
								>
									Dashboard access
								</Link>
							)}
							<UserMenu />
						</div>
					</details>
				</div>
			</header>
			<Sidebar
				processor={processor}
				manage={manage}
				version={version}
				collapsed={collapsed}
				onToggleCollapsed={() => {
					localStorage.setItem("tater-sidebar-collapsed", String(!collapsed));
					setCollapsed(!collapsed);
				}}
			/>
			<main className="workspace-main">
				<Outlet />
			</main>
		</div>
	);
}
