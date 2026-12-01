export function WorkStatus({ state }: { state: string }) {
	const label = (state || "idle").replaceAll("_", " ");
	const palette = ["completed", "replacement requested"].includes(label)
		? "badge-success"
		: ["waiting", "paused", "review", "warning", "quarantined"].includes(label)
			? "badge-warning"
			: ["failed", "error"].includes(label)
				? "badge-error"
				: ["running", "scanning", "preparing"].includes(label)
					? "badge-primary"
					: "badge-ghost";
	return <span className={`badge badge-sm capitalize whitespace-nowrap ${palette}`}>{label}</span>;
}
