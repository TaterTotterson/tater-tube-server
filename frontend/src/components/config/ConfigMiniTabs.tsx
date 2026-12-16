import type { ReactNode } from "react";

export interface ConfigMiniTab {
	id: string;
	label: string;
	icon?: ReactNode;
	count?: number;
}

interface ConfigMiniTabsProps<T extends string> {
	tabs: Array<ConfigMiniTab & { id: T }>;
	activeTab: T;
	label?: string;
	onChange: (tab: T) => void;
}

export function ConfigMiniTabs<T extends string>({
	tabs,
	activeTab,
	onChange,
	label = "Sections",
}: ConfigMiniTabsProps<T>) {
	return (
		<fieldset className="tube-tabs" aria-label={label}>
			{tabs.map((tab) => {
				const isActive = tab.id === activeTab;
				return (
					<button
						key={tab.id}
						type="button"
						aria-pressed={isActive}
						onClick={() => onChange(tab.id)}
					>
						{tab.icon}
						{tab.label}
						{tab.count !== undefined && (
							<span className={`badge badge-xs ${isActive ? "badge-secondary" : "badge-ghost"}`}>
								{tab.count}
							</span>
						)}
					</button>
				);
			})}
		</fieldset>
	);
}
