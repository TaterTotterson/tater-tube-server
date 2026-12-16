import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Film, RefreshCw, Save, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { apiClient } from "../../api/client";
import type { ConfigResponse, SeekPreviewsConfig } from "../../types/config";

const statusKey = ["seek-previews", "status"] as const;

export function SeekPreviewsConfigSection({
	config,
	onUpdate,
	isUpdating,
}: {
	config: ConfigResponse;
	onUpdate: (section: string, data: SeekPreviewsConfig) => Promise<void>;
	isUpdating: boolean;
}) {
	const saved = config.seek_previews?.enabled === true;
	const [enabled, setEnabled] = useState(saved);
	useEffect(() => setEnabled(saved), [saved]);
	const queryClient = useQueryClient();
	const { data: status, isError } = useQuery({
		queryKey: statusKey,
		queryFn: () => apiClient.getSeekPreviewStatus(),
		refetchInterval: 2000,
	});
	const scan = useMutation({
		mutationFn: () => apiClient.scanSeekPreviews(),
		onSettled: () => queryClient.invalidateQueries({ queryKey: statusKey }),
	});
	const progress = status?.total ? Math.round((status.checked / status.total) * 100) : 0;
	const stats = [
		{ label: "Created", value: status?.created ?? 0 },
		{ label: "Reused", value: status?.reused ?? 0 },
		{ label: "In queue", value: Math.max(0, (status?.total ?? 0) - (status?.checked ?? 0)) },
		{ label: "Skipped", value: status?.failed ?? 0 },
	];

	return (
		<div className="space-y-5">
			<section className="rounded-2xl border border-primary/20 bg-primary/5 p-5">
				<div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
					<div className="flex gap-4">
						<div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
							<Film className="h-5 w-5" aria-hidden="true" />
						</div>
						<div>
							<h3 className="font-bold text-lg">Automatic seek previews</h3>
							<p className="mt-1 max-w-xl text-base-content/65 text-sm">
								Save one <code>.tater-preview.bif</code> beside each video, with a thumbnail about
								every 10 seconds. New and replaced videos are picked up by library scans.
							</p>
						</div>
					</div>
					<label className="flex shrink-0 items-center gap-3 rounded-xl border border-base-300 bg-base-100/80 px-4 py-3 text-sm">
						<span className="font-semibold">Generate previews</span>
						<input
							type="checkbox"
							className="toggle toggle-primary"
							checked={enabled}
							disabled={isUpdating}
							onChange={(event) => setEnabled(event.target.checked)}
						/>
					</label>
				</div>
				<div className="mt-4 flex flex-wrap items-center justify-between gap-3">
					<p className="text-base-content/65 text-sm">
						Media folders need write access. Playback, Breaks &amp; Credits, and Library
						Optimization take priority.
					</p>
					<button
						type="button"
						className="btn btn-primary btn-sm"
						disabled={enabled === saved || isUpdating}
						onClick={async () => {
							await onUpdate("seek_previews", { enabled });
							await queryClient.invalidateQueries({ queryKey: statusKey });
						}}
					>
						<Save className="h-4 w-4" /> Save Seek Previews
					</button>
				</div>
			</section>

			<section className="rounded-2xl border border-base-300 bg-base-100/60 p-5">
				<div className="flex flex-wrap items-center justify-between gap-3">
					<div>
						<h3 className="font-bold text-lg">Scan activity</h3>
						<output className="mt-1 block text-base-content/65 text-sm">
							{isError
								? "Seek preview status is unavailable"
								: status?.message || "Checking scanner status"}
						</output>
					</div>
					<button
						type="button"
						className="btn btn-outline btn-sm"
						disabled={!status?.enabled || status.running || scan.isPending}
						onClick={() => scan.mutate()}
					>
						<RefreshCw
							className={`h-4 w-4 ${status?.running && status.state !== "waiting" ? "animate-spin" : ""}`}
						/>{" "}
						Scan missing now
					</button>
				</div>
				<dl className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
					{stats.map(({ label, value }) => (
						<div key={label} className="rounded-xl border border-base-300 p-3">
							<dt className="text-base-content/65 text-sm">{label}</dt>
							<dd className="font-bold text-xl tabular-nums">{value.toLocaleString()}</dd>
						</div>
					))}
				</dl>
				{status?.running && (
					<div className="mt-4 space-y-2">
						<p className="truncate text-sm">{status.current_file || status.message}</p>
						<progress
							className="progress progress-primary w-full"
							value={progress}
							max={100}
							aria-label="Seek preview scan progress"
						/>
					</div>
				)}
				{(status?.last_error || scan.error) && (
					<div className="alert alert-warning mt-4 text-sm">
						<TriangleAlert className="h-4 w-4" />
						<span className="break-all">{status?.last_error || scan.error?.message}</span>
					</div>
				)}
			</section>
		</div>
	);
}
