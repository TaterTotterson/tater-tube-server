import { ConfigMiniTabs } from "../components/config/ConfigMiniTabs";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Archive, ChevronLeft, ChevronRight, Search, ShieldAlert, Trash2 } from "lucide-react";
import { useState } from "react";
import { apiClient } from "../api/client";
import { WorkStatus } from "../components/processing/WorkStatus";
import {
	WorkspaceHeading,
	WorkspacePanel,
	workError,
	workspaceBytes,
	workspaceDate,
} from "../components/ui/WorkspacePanel";
import { useConfirm } from "../contexts/ModalContext";
import { libraryCleanupKey, useLibraryCleanup } from "../hooks/useWorkspace";
import type { CleanupAction, CleanupFinding } from "../types/processing";

const pageSize = 30;

export function LibraryCleanupPage() {
	const [status, setStatus] = useState("review");
	const [search, setSearch] = useState("");
	const [offset, setOffset] = useState(0);
	const [notice, setNotice] = useState<{ text: string; error: boolean }>();
	const list = useLibraryCleanup(status, search.trim(), offset, pageSize);
	const { confirmAction } = useConfirm();
	const queryClient = useQueryClient();

	const action = useMutation({
		mutationFn: ({
			row,
			kind,
			matchKey,
		}: {
			row: CleanupFinding;
			kind: CleanupAction;
			matchKey?: string;
		}) => apiClient.actOnCleanupFinding(row.id, kind, matchKey),
		onSuccess: (result) =>
			setNotice({ text: `File status updated to ${result.status}.`, error: false }),
		onError: (error) => setNotice({ text: workError(error), error: true }),
		onSettled: () => {
			if (list.data?.records.length === 1 && offset > 0) setOffset(offset - pageSize);
			return queryClient.invalidateQueries({ queryKey: libraryCleanupKey });
		},
	});
	const match = useMutation({ mutationFn: (id: string) => apiClient.matchCleanupFinding(id) });
	const busy = action.isPending || match.isPending;

	async function handleAction(row: CleanupFinding, kind: CleanupAction) {
		setNotice(undefined);
		const subject = row.path.split(/[\\/]/).at(-1) || row.path;
		let title = "Dismiss this finding?";
		let message = `Dismiss the report for ${subject}. The file stays in the library.`;
		let confirmText = "Dismiss";
		let matchKey: string | undefined;
		if (kind === "replace") {
			try {
				const result = await match.mutateAsync(row.id);
				matchKey = result.match_key;
				title = "Request a replacement?";
				message = `Move ${subject} to quarantine, then ask ${result.manager} to rescan and search for a replacement for ${result.title}.`;
				confirmText = "Quarantine and search";
			} catch (error) {
				setNotice({ text: workError(error), error: true });
				return;
			}
		}
		if (kind === "quarantine") {
			title = "Move this file to quarantine?";
			message = `Move ${subject} to a hidden folder beside the original location. You can recover the file from that folder.`;
			confirmText = "Move to quarantine";
		}
		if (kind === "delete") {
			title = "Permanently delete this file?";
			message = `Permanently delete ${subject} from the library. This cannot be undone.`;
			confirmText = "Delete file";
		}
		const approved = await confirmAction(title, message, {
			confirmText,
			type: kind === "delete" ? "error" : "warning",
			confirmButtonClass: kind === "delete" ? "btn-error" : "btn-primary",
			verificationText: kind === "delete" ? "DELETE" : undefined,
		});
		if (approved) action.mutate({ row, kind, matchKey });
	}

	return (
		<div className="space-y-5">
			<WorkspaceHeading
				title="Cleanup"
				description="Review files flagged by processing jobs and decide what to do with each one."
			/>
			<WorkspacePanel
				title="Flagged files"
				icon={ShieldAlert}
				action={
					list.data && (
						<span className="badge badge-warning badge-sm">
							{list.data.review.toLocaleString()} to review
						</span>
					)
				}
			>
				<div className="mb-4">
					<ConfigMiniTabs
						label="Finding status"
						tabs={[
							{ id: "review", label: "Needs review" },
							{ id: "all", label: "All findings" },
							{ id: "quarantined", label: "Quarantined" },
							{ id: "replacement requested", label: "Replacement requested" },
							{ id: "deleted", label: "Deleted" },
							{ id: "dismissed", label: "Dismissed" },
						]}
						activeTab={status}
						onChange={(value) => {
							setStatus(value);
							setOffset(0);
						}}
					/>
				</div>
				<div className="mb-4 flex flex-wrap gap-2">
					<label className="input min-w-0 grow">
						<Search size={16} aria-hidden="true" />
						<input
							type="search"
							aria-label="Search flagged files"
							placeholder="Search by name or path"
							value={search}
							onChange={(event) => {
								setSearch(event.target.value);
								setOffset(0);
							}}
						/>
					</label>
				</div>
				{notice && (
					<p
						role={notice.error ? "alert" : "status"}
						className={`mb-3 text-sm ${notice.error ? "text-error" : "text-success"}`}
					>
						{notice.text}
					</p>
				)}
				{list.isError && (
					<p className="text-sm text-error" role="alert">
						{workError(list.error)}
					</p>
				)}
				{list.isPending && <p className="text-sm text-base-content/65">Loading findings…</p>}
				{list.data?.records.length === 0 && (
					<p className="rounded-xl border border-base-300 p-4 text-sm text-base-content/65">
						{search ? "No findings match your search." : "No files in this view."}
					</p>
				)}
				<div className="space-y-3">
					{list.data?.records.map((row) => (
						<article key={row.id} className="rounded-xl border border-base-300 bg-base-200/65 p-4">
							<div className="flex flex-wrap items-start justify-between gap-2">
								<div className="min-w-0">
									<h3 className="break-all font-semibold">
										{row.path.split(/[\\/]/).at(-1) || row.path}
									</h3>
									<p className="mt-0.5 break-all text-xs text-base-content/55">{row.path}</p>
								</div>
								<WorkStatus state={row.status} />
							</div>
							<p className="mt-3 text-sm">
								{row.task} · {workspaceBytes(row.size)} · {workspaceDate(row.detected_at)}
							</p>
							{row.status === "review" && row.task === "Library Optimization" && (
								<p className="mt-2 text-sm">
									Optimization stopped after one attempt. Dismissing this notice keeps the file in
									place and won’t retry it.
									{row.review_only && " This error alone doesn’t mean the video is damaged."}
								</p>
							)}
							{row.evidence && (
								<div className="mt-2 text-sm">
									<strong className="text-base-content/70">Diagnostic evidence</strong>
									<p className="mt-2 break-words whitespace-pre-wrap text-base-content/65">
										{row.evidence}
									</p>
								</div>
							)}
							{row.manager && <p className="mt-2 text-xs text-base-content/70">{row.manager}</p>}
							{row.quarantine_path && (
								<p className="mt-1 break-all text-xs text-base-content/65">
									Quarantine location · {row.quarantine_path}
								</p>
							)}
							{row.status === "review" && (
								<div className="mt-3 flex flex-wrap gap-2">
									{!row.review_only &&
										list.data?.has_managers &&
										(row.library_type === "movies" || row.library_type === "tv") && (
											<button
												type="button"
												className="btn btn-primary btn-sm"
												disabled={busy}
												onClick={() => void handleAction(row, "replace")}
											>
												Find replacement match
											</button>
										)}
									{!row.review_only && (
										<>
											<button
												type="button"
												className="btn btn-outline btn-sm"
												disabled={busy}
												onClick={() => void handleAction(row, "quarantine")}
											>
												<Archive size={15} /> Quarantine
											</button>
											<button
												type="button"
												className="btn btn-ghost btn-sm text-error"
												disabled={busy}
												onClick={() => void handleAction(row, "delete")}
											>
												<Trash2 size={15} /> Delete file
											</button>
										</>
									)}
									<button
										type="button"
										className="btn btn-ghost btn-sm"
										disabled={busy}
										onClick={() => void handleAction(row, "dismiss")}
									>
										Dismiss
									</button>
								</div>
							)}
						</article>
					))}
				</div>
				{list.data && list.data.total > pageSize && (
					<div className="mt-4 flex items-center justify-end gap-2 text-sm">
						<button
							type="button"
							className="btn btn-square btn-ghost btn-sm"
							aria-label="Previous page"
							disabled={offset === 0}
							onClick={() => setOffset(Math.max(0, offset - pageSize))}
						>
							<ChevronLeft size={18} />
						</button>
						{offset + 1}–{Math.min(offset + pageSize, list.data.total)} of {list.data.total}
						<button
							type="button"
							className="btn btn-square btn-ghost btn-sm"
							aria-label="Next page"
							disabled={offset + pageSize >= list.data.total}
							onClick={() => setOffset(offset + pageSize)}
						>
							<ChevronRight size={18} />
						</button>
					</div>
				)}
			</WorkspacePanel>
		</div>
	);
}
