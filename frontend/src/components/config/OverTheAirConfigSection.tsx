import { useEffect, useState } from "react";
import { workError, WorkspacePanel } from "../ui/WorkspacePanel";

export function OverTheAirConfigSection({ address, onSave, isUpdating }: {
	address: string;
	onSave: (address: string) => Promise<void>;
	isUpdating: boolean;
}) {
	const [host, setHost] = useState(address);
	const [error, setError] = useState("");
	useEffect(() => setHost(address), [address]);

	return (
		<WorkspacePanel title="HDHomeRun">
			<form className="max-w-md space-y-4" onSubmit={async (event) => {
				event.preventDefault();
				setError("");
				try {
					await onSave(host.trim());
				} catch (err) {
					setError(workError(err));
				}
			}}>
				<label htmlFor="hdhomerun-address" className="block font-medium">Tuner IP address</label>
				<input id="hdhomerun-address" className="input input-bordered w-full"
					placeholder="hdhomerun.local" autoComplete="off" spellCheck={false}
					aria-describedby="hdhomerun-help" value={host} disabled={isUpdating}
					onChange={(event) => setHost(event.target.value)} />
				<p className="tube-muted text-sm" id="hdhomerun-help">
					Leave this blank to find the tuner automatically. Viewers on the same station share one tuner.
				</p>
				{error && <p role="alert" className="text-error text-sm">{error}</p>}
				<button type="submit" className="btn btn-primary btn-sm" disabled={isUpdating || host.trim() === address}>
					{isUpdating ? "Saving…" : "Save"}
				</button>
			</form>
		</WorkspacePanel>
	);
}
