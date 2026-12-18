import { ConfigMiniTabs } from "../config/ConfigMiniTabs";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, Film, Folder, HardDrive, ScanSearch, Sparkles } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useLocalMediaScanStatus, useMediaMarkerStatus, useQueue } from "../../hooks/useApi";
import { useRetroCovers } from "../../hooks/useRetroCovers";
import { Pagination } from "../ui/Pagination";
import { WorkspacePanel, workspaceDate, workError } from "../ui/WorkspacePanel";
import { WorkStatus } from "./WorkStatus";

export function BackgroundQueue() {
	const optimizer = useQuery({
		queryKey: ["library-optimizer", "status"],
		queryFn: () => apiClient.getLibraryOptimizerStatus(),
		refetchInterval: 5000,
	});
	const previews = useQuery({
		queryKey: ["seek-previews", "status"],
		queryFn: () => apiClient.getSeekPreviewStatus(),
		refetchInterval: 5000,
	});
	const covers = useRetroCovers();
	const markers = useMediaMarkerStatus();
	const scan = useLocalMediaScanStatus();
	const jobs = [
		{
			title: "Media library scan",
			name: "local_media",
			icon: Folder,
			query: scan,
			state: scan.data?.phase,
			detail: scan.data?.message,
		},
		{
			title: "Library optimization",
			name: "library_optimizer",
			icon: HardDrive,
			query: optimizer,
			state: optimizer.data?.state,
			detail:
				optimizer.data?.state === "waiting"
					? optimizer.data.message
					: optimizer.data?.current_file || optimizer.data?.message,
		},
		{
			title: "Breaks & credits",
			name: "media_markers",
			icon: Film,
			query: markers,
			state: markers.data?.state,
			detail: markers.data?.current_file || markers.data?.message,
		},
		{
			title: "Retro pixel art",
			name: "retro_covers",
			icon: Sparkles,
			query: covers.query,
			state: covers.state,
			detail: covers.total ? `${covers.progress} · ${covers.detail}` : covers.detail,
		},
		{
			title: "Seek previews",
			name: "seek_previews",
			icon: ScanSearch,
			query: previews,
			state: previews.data?.state,
			detail: previews.data?.current_file || previews.data?.message,
		},
	];
	const [status, setStatus] = useState("");
	const [page, setPage] = useState(1);
	const limit = 10;
	const queue = useQueue({ status, offset: (page - 1) * limit, limit, refetchInterval: 5000 });
	const items = queue.data?.data ?? [];
	return (
		<div className="space-y-4">
			{queue.data?.meta?.playback_active && (
				<output className="tube-muted block">
					Someone is watching. Automatic scans and routine imports wait until playback ends.
					High-priority imports can still start.
				</output>
			)}
			<WorkspacePanel title="Background work" className="tube-directory">
				{jobs.map(({ title, name, icon: Icon, query, state, detail }) => (
					<Link key={name} className="tube-item" to={`/config/${name}`}>
						<span className="tube-symbol">
							<Icon />
						</span>
						<span className="flex-1">
							<strong>{title}</strong>
							<small>{query.error ? workError(query.error) : detail}</small>
						</span>
						<WorkStatus
							state={query.isError ? "error" : query.isPending ? "checking" : state || "idle"}
						/>
						<ChevronRight size={15} />
					</Link>
				))}
			</WorkspacePanel>
			<WorkspacePanel title="NZB queue">
				<div className="mb-3">
					<ConfigMiniTabs
						label="Queue status"
						tabs={[
							{ id: "", label: "All jobs" },
							{ id: "pending", label: "Waiting" },
							{ id: "processing", label: "Processing" },
							{ id: "completed", label: "Completed" },
							{ id: "failed", label: "Failed" },
						]}
						activeTab={status}
						onChange={(value) => {
							setStatus(value);
							setPage(1);
						}}
					/>
				</div>
				{queue.error ? (
					<p role="alert" className="text-error">
						{workError(queue.error)}
					</p>
				) : (
					!items.length && (
						<p className="tube-muted">
							{queue.isPending ? "Checking the queue…" : "No jobs in this view."}
						</p>
					)
				)}
				{items.map((item) => (
					<div className="tube-item" key={item.id}>
						<span className="flex-1">
							<strong>{item.nzb_display_name || item.nzb_path}</strong>
							<small>{item.error_message || item.stage || workspaceDate(item.updated_at)}</small>
						</span>
						<WorkStatus state={item.status} />
					</div>
				))}
				<Pagination
					currentPage={page}
					onPageChange={setPage}
					totalPages={Math.ceil((queue.data?.meta?.total ?? 0) / limit)}
				/>
			</WorkspacePanel>
		</div>
	);
}
