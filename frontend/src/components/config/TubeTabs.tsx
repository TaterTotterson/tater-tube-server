import { Link, useLocation, useSearchParams } from "react-router-dom";
import { useAuth } from "../../hooks/useAuth";

const tabs = [
	{ id: "general", label: "Schedule" },
	{ id: "channels", label: "Custom channels" },
	{ id: "commercials", label: "Commercials" },
	{ id: "bumpers", label: "Channel bumpers" },
] as const;
type TubeTab = (typeof tabs)[number]["id"];
export function useTubeTab(): TubeTab {
	const [params] = useSearchParams();
	return tabs.find((tab) => tab.id === params.get("tab"))?.id ?? "general";
}

export function TubeTabs({ counts = {} }: { counts?: Partial<Record<TubeTab, number>> }) {
	const { user, loginRequired } = useAuth();
	const tab = useTubeTab();
	const { pathname } = useLocation();
	if (loginRequired && !user?.is_admin) return null;
	return (
		<nav aria-label="Tube TV" className="tube-tabs">
			<Link to="/tv-guide" aria-current={pathname === "/tv-guide" ? "page" : undefined}>
				TV guide
			</Link>
			{tabs.map(({ id, label }) => (
				<Link
					key={id}
					to={id === "general" ? "/config/tube_tv" : `/config/tube_tv?tab=${id}`}
					aria-current={pathname === "/config/tube_tv" && tab === id ? "page" : undefined}
				>
					{label}
					{counts[id] !== undefined && <span className="tube-count">{counts[id]}</span>}
				</Link>
			))}
			<Link
				to="/config/tater_bumpers"
				aria-current={pathname === "/config/tater_bumpers" ? "page" : undefined}
			>
				Player bumpers
			</Link>
		</nav>
	);
}
