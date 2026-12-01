import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Layers, Pause, Play } from "lucide-react";
import { apiClient } from "../../api/client";
import type { ProcessorPolicy } from "../../types/processing";
import { WorkspacePanel, workError } from "../ui/WorkspacePanel";

const policyKey = ["processor-policy"] as const;

function useProcessorPolicy() {
	const queryClient = useQueryClient();
	const policy = useQuery({
		queryKey: policyKey,
		queryFn: () => apiClient.getProcessorPolicy(),
		refetchInterval: 15_000,
	});
	const save = useMutation({
		mutationFn: (value: Partial<ProcessorPolicy>) => apiClient.saveProcessorPolicy(value),
		onSuccess: (data) => queryClient.setQueryData(policyKey, data),
	});
	return { policy, save, error: save.error || policy.error };
}

export function ProcessorQueueButton() {
	const { policy, save, error } = useProcessorPolicy();
	const paused = policy.data?.paused;
	return (
		<div className="flex flex-col items-start gap-1 sm:items-end">
			<button
				type="button"
				className="btn btn-outline btn-sm"
				disabled={!policy.data || save.isPending}
				onClick={() => save.mutate({ paused: !paused })}
			>
				{paused ? <Play size={15} /> : <Pause size={15} />}
				{paused ? "Resume queue" : "Pause queue"}
			</button>
			{error && (
				<p className="text-xs text-error" role="alert">
					{workError(error)}
				</p>
			)}
		</div>
	);
}

export function ProcessorQueueSettings() {
	const { policy, save, error } = useProcessorPolicy();
	return (
		<WorkspacePanel title="Processing queue" icon={Layers}>
			<label className="flex flex-wrap items-center gap-3 text-sm">
				<span>Simultaneous Breaks &amp; Credits scans</span>
				<select
					className="select select-sm w-auto"
					value={policy.data?.marker_jobs ?? 1}
					disabled={!policy.data || save.isPending}
					onChange={(event) => save.mutate({ marker_jobs: Number(event.target.value) })}
				>
					<option value={1}>1 scan</option>
					<option value={2}>2 scans</option>
				</select>
			</label>
			<p className="mt-2 text-sm text-base-content/65">
				The next scan uses this limit. Library Optimization and Seek Previews each run one file at a
				time.
			</p>
			{error && (
				<p className="mt-2 text-sm text-error" role="alert">
					{workError(error)}
				</p>
			)}
		</WorkspacePanel>
	);
}
