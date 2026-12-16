import { useQuery } from "@tanstack/react-query";
import {
	FolderOpen,
	Link2,
	Check,
	ClipboardList,
	Cpu,
	HardDrive,
	Layers,
	ShieldAlert,
} from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { Link } from "react-router-dom";
import { apiClient } from "../api/client";
import { ArrsConfigSection } from "../components/config/ArrsConfigSection";
import { AuthConfigSection } from "../components/config/AuthConfigSection";
import { ConfigMiniTabs } from "../components/config/ConfigMiniTabs";
import { LibraryOptimizerConfigSection } from "../components/config/LibraryOptimizerConfigSection";
import { LocalMediaConfigSection } from "../components/config/LocalMediaConfigSection";
import { MediaMarkersConfigSection } from "../components/config/MediaMarkersConfigSection";
import { SeekPreviewsConfigSection } from "../components/config/SeekPreviewsConfigSection";
import { TranscodingConfigSection } from "../components/config/TranscodingConfigSection";
import {
	ProcessorQueueButton,
	ProcessorQueueSettings,
} from "../components/processing/ProcessorQueue";
import { ProcessorLinkSettings, useProcessorLink } from "../components/processing/ProcessingNodes";
import { WorkStatus } from "../components/processing/WorkStatus";
import {
	WorkspaceHeading,
	WorkspaceMetric,
	WorkspacePanel,
	workError,
	workspaceBytes,
} from "../components/ui/WorkspacePanel";
import { useConfig, useUpdateConfigSection } from "../hooks/useConfig";
import { useLibraryCleanup, useProcessorOverview } from "../hooks/useWorkspace";
import type { ConfigSection, ConfigUpdateRequest } from "../types/config";
import type { ProcessorJob } from "../types/processing";

function JobProgress({ job }: { job: ProcessorJob }) {
	return (
		<div className="rounded-xl border border-base-300 bg-base-200/65 p-3">
			<div className="flex flex-wrap items-center justify-between gap-2">
				<h3 className="text-sm font-semibold">{job.name}</h3>
				<WorkStatus state={job.state} />
			</div>
			{(job.file || job.message) && (
				<p className="mt-2 break-all text-sm text-base-content/70">
					{job.state === "waiting" && job.message ? job.message : job.file || job.message}
				</p>
			)}
			{job.running && (
				<progress
					className="progress progress-primary mt-2 w-full"
					aria-label={`${job.name} progress`}
					value={job.processed}
					max={Math.max(1, job.total)}
				/>
			)}
			<p className="mt-2 text-xs text-base-content/65">
				{job.completed.toLocaleString()} complete · {job.queued.toLocaleString()} queued
				{job.failed > 0 && (
					<span className="text-warning"> · {job.failed.toLocaleString()} failed</span>
				)}
			</p>
		</div>
	);
}

export function ProcessorOverview() {
	const overview = useProcessorOverview();
	const cleanup = useLibraryCleanup("review", "", 0, 1);
	const history = useQuery({
		queryKey: ["processor", "recent-results"],
		queryFn: () => apiClient.getLibraryOptimizerHistory({ limit: 5 }),
		refetchInterval: 10_000,
	});
	const link = useProcessorLink();
	const jobs = overview.data?.jobs ?? [];
	const current = jobs.find((job) => job.running && job.file) ?? jobs.find((job) => job.running);
	const queued = jobs.reduce((total, job) => total + job.queued, 0);
	const stats = overview.data?.savings;
	return (
		<div className="space-y-5 tube-settings">
			<WorkspaceHeading title="Processor overview">
				<div className="tube-actions">
					<Link className="btn" to="/libraries">
						<FolderOpen size={16} />
						Choose libraries
					</Link>
					<ProcessorQueueButton />
				</div>
			</WorkspaceHeading>
			<section className="tube-notice">
				<span className="tube-symbol">
					<Link2 />
				</span>
				<div className="flex-1">
					<strong>
						{link.isPending
							? "Checking server link…"
							: link.error
								? "Cannot check server link"
								: link.data?.has_token
									? "Server link"
									: "Link to your server"}
					</strong>
					<p className="tube-muted">
						{link.error
							? workError(link.error)
							: link.data?.has_token
								? link.data.status || "Server link configured"
								: "Create a pairing token under Settings → Processing nodes on the server."}
					</p>
				</div>
				<Link className="btn" to="/settings?tab=server">
					{link.data?.has_token ? "Manage link" : "Connect"}
				</Link>
			</section>
			{overview.isError && (
				<p className="alert alert-error text-sm" role="alert">
					{workError(overview.error)}
				</p>
			)}
			<div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
				<WorkspaceMetric
					label="Library size reduced"
					icon={HardDrive}
					featured
					value={stats ? workspaceBytes(stats.saved_bytes) : "—"}
					detail="Originals may still be in quarantine"
				/>
				<WorkspaceMetric
					label="Files optimized"
					icon={Check}
					value={stats?.completed_files.toLocaleString() ?? "—"}
					detail="Lifetime total"
				/>
				<WorkspaceMetric
					label="In queue"
					icon={Layers}
					value={overview.data ? queued.toLocaleString() : "—"}
					detail={
						overview.data ? `${overview.data.files.toLocaleString()} files indexed` : undefined
					}
				/>
				<WorkspaceMetric
					label="Flagged files"
					icon={ShieldAlert}
					value={cleanup.data?.review.toLocaleString() ?? "—"}
					detail="Awaiting review"
				/>
			</div>
			<div className="grid items-start gap-4 lg:grid-cols-2">
				<div className="space-y-4">
					<WorkspacePanel
						title="Current job"
						icon={Cpu}
						action={
							<Link to="/jobs" className="btn btn-ghost btn-sm">
								View jobs
							</Link>
						}
					>
						{current ? (
							<JobProgress job={current} />
						) : (
							<p className="text-sm text-base-content/65">
								{overview.isPending ? "Checking job status…" : "No job running."}
							</p>
						)}
					</WorkspacePanel>
					<WorkspacePanel title="Library health" className="tube-directory">
						<Link className="tube-item" to="/library-cleanup">
							<span className="tube-symbol">
								<ShieldAlert />
							</span>
							<span className="flex-1">
								Flagged files<small>{cleanup.data?.review ?? "—"} awaiting review</small>
							</span>
							<span className="tube-link">Review</span>
						</Link>
						<Link className="tube-item" to="/libraries">
							<span className="tube-symbol blue">
								<HardDrive />
							</span>
							<span className="flex-1">
								Indexed media
								<small>{overview.data ? workspaceBytes(overview.data.library_bytes) : "—"}</small>
							</span>
							<span className="tube-link">Manage</span>
						</Link>
					</WorkspacePanel>
				</div>
				<WorkspacePanel title="Library progress" icon={Layers}>
					<div className="grid gap-2">
						{jobs.map((job) => (
							<JobProgress job={job} key={job.name} />
						))}
					</div>
				</WorkspacePanel>
			</div>
			<WorkspacePanel
				title="Recent optimization results"
				icon={ClipboardList}
				action={
					<Link to="/jobs" className="btn btn-ghost btn-sm">
						View history
					</Link>
				}
			>
				{history.isError && (
					<p className="text-sm text-error" role="alert">
						{workError(history.error)}
					</p>
				)}
				{history.data?.records.length === 0 && (
					<p className="text-sm text-base-content/65">Optimization results will appear here.</p>
				)}
				<ul className="divide-y divide-base-300">
					{history.data?.records.map((row) => (
						<li
							key={row.path}
							className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm"
						>
							<div className="min-w-0">
								<div className="break-all font-medium">{row.path.split(/[\\/]/).at(-1)}</div>
								<div className="break-words text-xs text-base-content/65">{row.message}</div>
							</div>
							<div className="flex items-center gap-2">
								{Boolean(row.saved_bytes && row.saved_bytes > 0) && (
									<span className="whitespace-nowrap text-xs text-success">
										{workspaceBytes(row.saved_bytes)} smaller
									</span>
								)}
								<WorkStatus state={row.status} />
							</div>
						</li>
					))}
				</ul>
			</WorkspacePanel>
		</div>
	);
}

const jobTabs = [
	{ id: "library_optimizer", label: "Library Optimization" },
	{ id: "media_markers", label: "Breaks & Credits" },
	{ id: "seek_previews", label: "Seek Previews" },
] as const;

function LibraryMetrics() {
	const overview = useProcessorOverview();
	const codecs = Object.entries(overview.data?.codecs ?? {}).sort(
		(left, right) => right[1] - left[1],
	);
	return (
		<div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
			<WorkspaceMetric
				label="Videos indexed"
				value={overview.data?.files.toLocaleString() ?? "—"}
				icon={Layers}
			/>
			<WorkspaceMetric
				label="Library size"
				value={overview.data ? workspaceBytes(overview.data.library_bytes) : "—"}
				icon={HardDrive}
			/>
			<WorkspacePanel title="Video codecs" icon={Cpu}>
				<div className="flex flex-wrap gap-2">
					{codecs.slice(0, 5).map(([name, count]) => (
						<span className="badge badge-outline whitespace-nowrap" key={name}>
							{name.toUpperCase()} · {count.toLocaleString()}
						</span>
					))}
					{!codecs.length && (
						<span className="text-sm text-base-content/65">No videos indexed yet.</span>
					)}
				</div>
			</WorkspacePanel>
		</div>
	);
}

export function ProcessorPage({ page }: { page: "jobs" | "libraries" | "settings" }) {
	const config = useConfig();
	const update = useUpdateConfigSection();
	const [params, setParams] = useSearchParams();
	const tab = params.get("tab");
	const jobTab = jobTabs.find((t) => t.id === tab)?.id ?? "library_optimizer";
	const settingsTab =
		tab === "server" || tab === "managers" || tab === "access" ? tab : "processing";
	const selectTab = (tab: string) => setParams({ tab });
	const onUpdate = async (section: string, data: unknown) => {
		await update.mutateAsync({
			section: section as ConfigSection,
			config: { [section]: data } as ConfigUpdateRequest,
		});
	};

	if (config.isError)
		return (
			<p className="alert alert-error" role="alert">
				{workError(config.error)}
			</p>
		);
	if (!config.data) return <output>Loading configuration…</output>;
	const props = { config: config.data, onUpdate, isUpdating: update.isPending };

	if (page === "libraries") {
		return (
			<div className="space-y-5 tube-settings">
				<WorkspaceHeading
					title="Libraries"
					description="Add mounted media folders and choose which jobs run in each library."
				/>
				<LibraryMetrics />
				<LocalMediaConfigSection {...props} processor />
			</div>
		);
	}

	if (page === "jobs") {
		return (
			<div className="space-y-5 tube-settings">
				<WorkspaceHeading title="Jobs">
					<ProcessorQueueButton />
				</WorkspaceHeading>
				<ConfigMiniTabs
					tabs={jobTabs.map((tab) => ({ ...tab }))}
					activeTab={jobTab}
					onChange={selectTab}
				/>
				{jobTab === "library_optimizer" && <LibraryOptimizerConfigSection {...props} />}
				{jobTab === "media_markers" && <MediaMarkersConfigSection {...props} />}
				{jobTab === "seek_previews" && <SeekPreviewsConfigSection {...props} />}
			</div>
		);
	}

	return (
		<div className="space-y-5 tube-settings">
			<WorkspaceHeading title="Settings" />
			<ConfigMiniTabs
				tabs={[
					{ id: "processing", label: "Processing" },
					{ id: "server", label: "Server link" },
					{ id: "managers", label: "Media managers" },
					{ id: "access", label: "Access" },
				]}
				activeTab={settingsTab}
				onChange={selectTab}
			/>
			{settingsTab === "processing" && (
				<div className="space-y-4">
					<ProcessorQueueSettings />
					<WorkspacePanel title="Video conversion" icon={Cpu}>
						<TranscodingConfigSection {...props} />
					</WorkspacePanel>
				</div>
			)}
			{settingsTab === "server" && <ProcessorLinkSettings />}
			{settingsTab === "managers" && (
				<WorkspacePanel title="Radarr & Sonarr">
					<p className="mb-4 text-sm text-base-content/65">
						Use the same media mount paths in the Processor and your managers to match files for
						replacement.
					</p>
					<ArrsConfigSection {...props} cleanupOnly />
				</WorkspacePanel>
			)}
			{settingsTab === "access" && <AuthConfigSection config={props.config} />}
		</div>
	);
}
