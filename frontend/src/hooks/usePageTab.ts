import { useSearchParams } from "react-router-dom";

// Keep the selected view in the URL, alongside any existing filters or dialog.
export function usePageTab<T extends string>(
	allowed: readonly T[],
	defaultTab: T,
	parameter = "view",
) {
	const [params, setParams] = useSearchParams();
	const current = allowed.find((id) => id === params.get(parameter)) ?? defaultTab;
	function select(tab: T) {
		setParams(
			(previous) => {
				const next = new URLSearchParams(previous);
				if (tab === defaultTab) next.delete(parameter);
				else next.set(parameter, tab);
				return next;
			},
			{ replace: true, preventScrollReset: true },
		);
	}
	return [current, select] as const;
}
