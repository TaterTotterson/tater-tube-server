import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link2, Network, Plus, Unplug } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useConfirm } from "../../contexts/ModalContext";
import { processingNodesKey, useProcessingNodes } from "../../hooks/useWorkspace";
import { WorkStatus } from "./WorkStatus";
import { WorkspacePanel, workError, workspaceBytes, workspaceDate } from "../ui/WorkspacePanel";

export function ProcessingNodes({ configure = false }: { configure?: boolean }) {
	const nodes = useProcessingNodes();
	const queryClient = useQueryClient();
	const { confirmAction } = useConfirm();
	const [name, setName] = useState("");
	const [created, setCreated] = useState<{ id: string; token: string } | undefined>();
	const add = useMutation({
		mutationFn: () => apiClient.createProcessingNode(name),
		onSuccess: (node) => {
			setCreated(node);
			setName("");
			void queryClient.invalidateQueries({ queryKey: processingNodesKey });
		},
	});
	const remove = useMutation({
		mutationFn: (id: string) => apiClient.revokeProcessingNode(id),
		onSuccess: (_, id) => {
			if (created?.id === id) setCreated(undefined);
			void queryClient.invalidateQueries({ queryKey: processingNodesKey });
		},
	});
	const error = add.error || remove.error || nodes.error;
	return (
		<WorkspacePanel
			title="Processing Nodes"
			icon={Network}
			action={
				!configure && (
					<Link to="/config/processing_nodes" className="btn btn-ghost btn-sm">
						Manage nodes
					</Link>
				)
			}
		>
			{configure && (
				<form
					className="mb-4 flex flex-wrap items-end gap-2"
					onSubmit={(event) => {
						event.preventDefault();
						add.mutate();
					}}
				>
					<label className="grid min-w-0 flex-1 gap-1 text-sm">
						Node name
						<input
							className="input w-full"
							maxLength={80}
							value={name}
							placeholder="Media processing PC"
							onChange={(event) => setName(event.target.value)}
							required
						/>
					</label>
					<button
						className="btn btn-primary"
						type="submit"
						disabled={!name.trim() || add.isPending}
					>
						<Plus size={16} /> Add node
					</button>
				</form>
			)}
			{created && (
				<div className="mb-4 rounded-xl border border-primary/30 bg-primary/5 p-3">
					<label className="grid gap-2 text-sm">
						<span>
							Paste this token into the Processor’s Server link settings along with this dashboard’s
							URL.
						</span>
						<input
							className="input w-full font-mono"
							aria-label="Pairing token"
							value={created.token}
							readOnly
							onFocus={(event) => event.target.select()}
						/>
					</label>
					<button
						type="button"
						className="btn btn-ghost btn-sm mt-2"
						onClick={() => setCreated(undefined)}
					>
						Hide token
					</button>
				</div>
			)}
			{error && (
				<p className="mb-3 text-sm text-error" role="alert">
					{workError(error)}
				</p>
			)}
			{nodes.isPending && <p className="text-sm text-base-content/65">Loading nodes…</p>}
			{nodes.data?.length === 0 && (
				<p className="text-sm text-base-content/65">No processing nodes paired.</p>
			)}
			<div className="space-y-3">
				{nodes.data?.map((node) => {
					const job =
						node.jobs?.find((item) => item.running && item.file) ??
						node.jobs?.find((item) => item.running);
					const queued = node.jobs?.reduce((total, item) => total + item.queued, 0) ?? 0;
					const completed = node.jobs?.reduce((total, item) => total + item.completed, 0) ?? 0;
					return (
						<div key={node.id} className="rounded-xl border border-base-300 bg-base-200/60 p-3">
							<div className="flex flex-wrap items-center justify-between gap-2">
								<div className="flex min-w-0 items-center gap-2">
									<span className="break-all text-sm font-semibold">{node.name}</span>
									<span
										className={`badge badge-sm ${node.online ? "badge-success" : "badge-ghost"}`}
									>
										{node.online ? "Online" : "Offline"}
									</span>
								</div>
								{configure && (
									<button
										type="button"
										className="btn btn-ghost btn-sm text-error"
										disabled={remove.isPending}
										onClick={async () => {
											if (
												await confirmAction(
													"Revoke node access?",
													`${node.name} will need a new token to reconnect.`,
													{ confirmText: "Revoke" },
												)
											) {
												remove.mutate(node.id);
											}
										}}
									>
										<Unplug size={15} /> Revoke
									</button>
								)}
							</div>
							{node.online ? (
								<div className="mt-2 space-y-2 text-xs text-base-content/70">
									<div className="flex flex-wrap items-center gap-2">
										<WorkStatus state={job?.state || "idle"} />
										<span className="break-all">
											{[
												job?.name,
												job?.state === "waiting" && job.message
													? job.message
													: job?.file || job?.message,
											]
												.filter(Boolean)
												.join(" · ")}
										</span>
									</div>
									{job && (
										<progress
											aria-label="Current job progress"
											className="progress progress-primary w-full"
											value={job.processed}
											max={Math.max(1, job.total)}
										/>
									)}
									<p>
										{queued.toLocaleString()} queued · {completed.toLocaleString()} completed ·{" "}
										{workspaceBytes(node.savings?.saved_bytes)} reduced from media
									</p>
								</div>
							) : (
								<p className="mt-1 text-xs text-base-content/65">
									Last seen {workspaceDate(node.last_seen)}
								</p>
							)}
						</div>
					);
				})}
			</div>
		</WorkspacePanel>
	);
}

const linkKey = ["processor-link"] as const;

export function useProcessorLink() {
	return useQuery({
		queryKey: linkKey,
		queryFn: () => apiClient.getProcessorLink(),
		refetchInterval: 5_000,
	});
}
export function ProcessorLinkSettings() {
	const queryClient = useQueryClient();
	const link = useProcessorLink();
	const [url, setURL] = useState("");
	const [token, setToken] = useState("");
	const [pause, setPause] = useState(true);
	const savedURL = link.data?.url;
	const savedPause = link.data?.pause_during_playback;

	useEffect(() => {
		setURL(savedURL ?? "");
		setPause(savedURL ? !!savedPause : true);
		setToken("");
	}, [savedURL, savedPause]);

	const save = useMutation({
		mutationFn: (disconnect: boolean) =>
			apiClient.saveProcessorLink({
				url: disconnect ? "" : url,
				token: disconnect ? "" : token,
				pause_during_playback: !disconnect && pause,
			}),
		onSuccess: () => {
			setToken("");
			void queryClient.invalidateQueries({ queryKey: linkKey });
		},
	});

	return (
		<WorkspacePanel title="Server link" icon={Link2}>
			<p className="mb-4 text-sm text-base-content/65">
				Pair with Tater Tube Server to report processing activity and share its playback status.
			</p>
			<form
				className="grid gap-3"
				onSubmit={(event) => {
					event.preventDefault();
					save.mutate(false);
				}}
			>
				<label className="grid gap-1 text-sm">
					Server dashboard URL
					<input
						className="input w-full"
						type="url"
						value={url}
						placeholder="http://server:8080"
						onChange={(event) => setURL(event.target.value)}
						required
					/>
				</label>
				<label className="grid gap-1 text-sm">
					Pairing token
					<input
						className="input w-full font-mono"
						type="password"
						autoComplete="off"
						value={token}
						placeholder={
							link.data?.has_token && savedURL === url
								? "Token saved"
								: "Token from Server → Processing Nodes"
						}
						onChange={(event) => setToken(event.target.value)}
					/>
				</label>
				<label className="flex items-center gap-2 text-sm">
					<input
						className="toggle toggle-primary toggle-sm"
						type="checkbox"
						checked={pause}
						onChange={(event) => setPause(event.target.checked)}
					/>
					Use the linked server’s playback status for job pauses
				</label>
				<div className="flex flex-wrap items-center gap-2">
					<button type="submit" className="btn btn-primary btn-sm" disabled={save.isPending}>
						Save link
					</button>
					{savedURL && (
						<button
							type="button"
							className="btn btn-ghost btn-sm"
							disabled={save.isPending}
							onClick={() => save.mutate(true)}
						>
							Disconnect
						</button>
					)}
				</div>
			</form>
			{savedURL && (
				<output className="mt-3 text-sm">
					{link.data?.status || "Waiting for the first check-in"}
					{link.data?.playback_active ? " · Playback active" : ""}
				</output>
			)}
			{(save.error || link.error) && (
				<p className="mt-3 text-sm text-error" role="alert">
					{workError(save.error || link.error)}
				</p>
			)}
		</WorkspacePanel>
	);
}
