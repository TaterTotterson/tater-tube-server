import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Archive, HardDrive, Save } from "lucide-react";
import { useState } from "react";
import { apiClient } from "../../api/client";
import { useGameSettings } from "../../hooks/useGameSettings";
import type { GameDashboard, TaterPakSettings } from "../../types/config";
import { ConfigMiniTabs } from "./ConfigMiniTabs";
import { bytes, TaterPakManager } from "./TaterPakManager";

type Section = "systems" | "backups" | "compression" | "playback";

const progressStages = {
	preparing: "Preparing",
	encoding: "Compressing",
	optimizing: "Testing disc layout",
	verifying: "Verifying",
	saving: "Saving",
};

function CurrentROMProgress({ job }: { job: GameDashboard["packing"] }) {
	const progress = job.progress;
	const measured = progress && progress.total > 0 ? progress : undefined;
	return (
		<div className="space-y-1.5">
			<div className="flex flex-wrap justify-between gap-x-3 gap-y-1">
				<div className="min-w-0">
					<p className="tube-muted">Current ROM</p>
					<strong className="break-words">{job.current}</strong>
				</div>
				<div className="text-sm sm:text-right">
					<p>
						{progress ? progressStages[progress.phase] : "Working…"}
						{progress?.members === 2 && ` · File ${progress.member} of 2`}
						{measured && ` · ${Math.floor((100 * measured.done) / measured.total)}%`}
					</p>
					{measured && (
						<p className="tube-muted">
							{bytes(measured.done)} / {bytes(measured.total)}
						</p>
					)}
				</div>
			</div>
			<progress
				className="progress progress-primary w-full"
				aria-label="Current ROM progress"
				value={measured?.done}
				max={measured?.total || 1}
			/>
		</div>
	);
}

export function TaterPak() {
	const [draft, setDraft] = useState<TaterPakSettings>();
	const { data, saving, scanStatus, submit, failure } = useGameSettings(draft, () =>
		setDraft(undefined),
	);
	if (!data) return <output>{failure || "Loading TaterPak…"}</output>;
	return (
		<div className="min-w-0 space-y-4">
			<TaterPakControls
				data={data}
				scanStatus={scanStatus}
				settings={draft ?? data.settings.taterpak ?? {}}
				dirty={!!draft}
				onChange={setDraft}
			/>
			{failure && (
				<p className="alert alert-error" role="alert">
					{failure}
				</p>
			)}
			{draft && (
				<div className="tube-actions workspace-panel">
					<button
						type="button"
						className="btn btn-primary"
						disabled={saving || data.packing.running}
						onClick={() => submit({ ...data.settings, taterpak: draft })}
					>
						<Save size={16} />
						{saving ? "Saving…" : "Save settings"}
					</button>
					<button type="button" className="btn btn-ghost" onClick={() => setDraft(undefined)}>
						Reset changes
					</button>
					<span className="tube-muted text-sm">Applies changes from all TaterPak sections.</span>
				</div>
			)}
		</div>
	);
}

function TaterPakControls({
	data,
	settings,
	dirty,
	scanStatus,
	onChange,
}: {
	data: GameDashboard;
	settings: TaterPakSettings;
	dirty: boolean;
	scanStatus: string;
	onChange: (settings: TaterPakSettings) => void;
}) {
	const [tab, setTab] = useState<Section>("systems");
	const client = useQueryClient();
	const job = data.packing;
	const cancel = useMutation({
		mutationFn: () => apiClient.cancelGamePacking(),
		onSuccess: (next) => client.setQueryData(["game-library"], next),
	});

	const update = (patch: Partial<TaterPakSettings>) => onChange({ ...settings, ...patch });
	const done = job.packed + job.skipped + job.failed;
	const operation =
		job.operation === "restore"
			? "Restoring"
			: job.operation === "discard"
				? "Deleting backups"
				: "Packing";
	const saved = job.sourceBytes - job.packedBytes;
	const active = job.running;
	const packing = job.operation === "manage";
	const managing = tab === "systems" || tab === "backups";
	const compact = !active && !job.failure && !job.warning && !job.canceled && managing;

	return (
		<>
			<div className="flex flex-wrap items-center gap-3 text-sm">
				<span className={data.taterpakAvailable ? "tube-state positive" : "tube-state"}>
					{data.taterpakAvailable ? "Worker ready" : "Worker unavailable"}
				</span>
				<span className="tube-muted">
					{data.archives.toLocaleString()} {data.archives === 1 ? "archive" : "archives"}
				</span>
				{scanStatus && <output>{scanStatus}</output>}
			</div>
			{!data.taterpakAvailable && (
				<p className="alert">
					Install taterpak-worker on the server or use a build with TaterPak included.
				</p>
			)}
			<ConfigMiniTabs<Section>
				label="TaterPak sections"
				activeTab={tab}
				onChange={setTab}
				tabs={[
					{ id: "systems", label: "Systems" },
					{ id: "backups", label: "Backups" },
					{ id: "compression", label: "Compression" },
					{ id: "playback", label: "Playback & cache" },
				]}
			/>
			{job.operation && (active || managing) && (
				<details
					key={compact ? "done" : "progress"}
					open={!compact}
					className={compact ? "tube-muted text-sm" : "workspace-panel space-y-2"}
				>
					<summary className={compact ? "cursor-pointer" : "hidden"}>
						Last job · {job.packed}{" "}
						{job.operation === "restore"
							? "restored"
							: job.operation === "discard"
								? "backups deleted"
								: "packed"}{" "}
						· {job.skipped} skipped · Details
					</summary>
					<div className="space-y-2 text-sm" aria-live="polite">
						<div className="flex flex-wrap justify-between gap-2">
							<strong>
								{job.refreshing
									? job.canceled
										? "Canceled · Refreshing library"
										: "Refreshing library"
									: active
										? operation
										: job.canceled
											? "Canceled"
											: job.failure
												? "Finished with errors"
												: job.warning
													? "Finished with warnings"
													: "Finished"}{" "}
								·{" "}
								{job.system === "*"
									? "All systems"
									: (data.systems.find((s) => s.id === job.system)?.label ?? job.system)}
							</strong>
						</div>
						<div className="flex flex-wrap justify-between gap-1">
							<span className="tube-muted">Overall progress</span>
							<span>
								{done.toLocaleString()} of {job.total.toLocaleString()} games processed
							</span>
						</div>
						<progress
							className="progress progress-secondary w-full"
							aria-label="Overall progress"
							value={active && !job.total ? undefined : done}
							max={job.total || 1}
						/>
						{active &&
							!job.refreshing &&
							(packing && job.current ? (
								<CurrentROMProgress job={job} />
							) : (
								<p className="break-all">{job.current || "Waiting for next game…"}</p>
							))}
						<p>
							{job.packed}{" "}
							{job.operation === "restore"
								? "restored"
								: job.operation === "discard"
									? "backups deleted"
									: "packed"}{" "}
							· {job.skipped} skipped · {job.failed} failed
						</p>
						{job.operation !== "restore" && job.operation !== "discard" && job.sourceBytes > 0 && (
							<p>
								{bytes(job.sourceBytes)} → {bytes(job.packedBytes)} · {bytes(Math.abs(saved))}{" "}
								{saved >= 0 ? "saved" : "larger"} (
								{((100 * Math.abs(saved)) / job.sourceBytes).toFixed(1)}%)
							</p>
						)}
						{job.failure && (
							<p role="alert" className="alert alert-error break-all">
								{job.failure}
							</p>
						)}
						{job.warning && (
							<output className="alert alert-warning break-all">{job.warning}</output>
						)}
					</div>
					{active && !job.refreshing ? (
						<button
							type="button"
							className="btn btn-outline"
							disabled={cancel.isPending}
							onClick={() => cancel.mutate()}
						>
							Cancel job
						</button>
					) : null}
				</details>
			)}
			{cancel.error && (
				<p role="alert" className="alert alert-error">
					{cancel.error.message}
				</p>
			)}
			{settings.disabled && tab !== "playback" && (
				<p className="tube-notice">
					TaterPak is disabled.{" "}
					<button type="button" className="tube-link" onClick={() => setTab("playback")}>
						Enable in Playback &amp; cache
					</button>
				</p>
			)}
			{dirty && managing && (
				<p className="tube-notice">Save or reset your changes before starting a job.</p>
			)}
			<div className="min-w-0 space-y-4">
				<TaterPakManager
					data={data}
					settings={settings}
					dirty={dirty}
					visible={tab === "systems"}
				/>
				<TaterPakManager
					data={data}
					settings={settings}
					dirty={dirty}
					visible={tab === "backups"}
					backupsOnly
				/>
				{tab === "compression" && (
					<fieldset disabled={active} className="workspace-panel space-y-4">
						<h2 className="flex items-center gap-2 font-semibold">
							<Archive size={19} />
							Compression defaults
						</h2>
						<div className="grid gap-3 sm:grid-cols-2">
							<label className="space-y-1">
								<span className="block font-medium">Default compression mode</span>
								<select
									className="select select-bordered w-full"
									disabled={active}
									value={settings.mode ?? "32"}
									onChange={(e) => update({ mode: e.target.value as TaterPakSettings["mode"] })}
								>
									<option value="32">Standard · 32 inputs</option>
									<option value="64">Maximum · 64 inputs</option>
									<option value="fast">Fast load</option>
								</select>
								<span className="tube-muted block text-sm">
									3DO, Switch and Switch 2 use Fast load with 32 MiB blocks.
								</span>
							</label>

							<label className="space-y-1">
								<span className="block font-medium">After compression</span>
								<select
									className="select select-bordered w-full"
									value={settings.deleteOriginals ? "delete" : "backup"}
									onChange={(e) => update({ deleteOriginals: e.target.value === "delete" })}
								>
									<option value="backup">Keep a hidden backup</option>
									<option value="delete">Delete original after verification</option>
								</select>
							</label>
						</div>
						<p
							className={
								settings.deleteOriginals ? "alert alert-warning text-sm" : "tube-muted text-sm"
							}
						>
							{settings.deleteOriginals
								? "New packing jobs will permanently delete originals after verification."
								: "Backups never expire. They use disk space until you delete them."}
						</p>

						<p className="tube-muted text-sm">
							Archives include game details such as the title, system and region. Game Library keeps
							cover art separate. Verified archives become the library copy even when they use more
							space.
						</p>
					</fieldset>
				)}
				{tab === "playback" && (
					<>
						<section className="workspace-panel space-y-3">
							<label className="flex items-center gap-3 font-semibold">
								<input
									type="checkbox"
									className="toggle toggle-primary"
									disabled={active}
									checked={!settings.disabled}
									onChange={(e) => update({ disabled: !e.target.checked })}
								/>
								Enable TaterPak and serve packed games
							</label>
							<p className="tube-muted">
								Players see original filenames and receive restored game files.{" "}
								{data.archives.toLocaleString()} archives found in the ROM library.
							</p>
							<p className="text-sm">
								{data.taterMount
									? "TaterMount is configured. Check each share for its connection status."
									: "To share packed games over SMB, give the Docker container access to /dev/fuse and SYS_ADMIN."}
							</p>
						</section>
						<fieldset disabled={active} className="workspace-panel space-y-4">
							<h2 className="flex items-center gap-2 font-semibold">
								<HardDrive size={19} /> Playback cache
							</h2>
							<div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
								{(["memoryMiB", "diskGiB"] as const).map((key) => {
									const memory = key === "memoryMiB";
									return (
										<label key={key} className="space-y-1">
											<span className="block font-medium">
												{memory ? "Memory limit (MiB)" : "Disk limit (GiB)"}
											</span>
											<input
												className="input input-bordered w-full"
												type="number"
												min={memory ? 32 : 1}
												max={memory ? 16384 : 4096}
												value={settings[key] ?? (memory ? 512 : 20)}
												onChange={(e) => update({ [key]: Number(e.target.value) })}
											/>
											<small>{bytes(memory ? data.cache.memory : data.cache.disk)} in use</small>
										</label>
									);
								})}
							</div>
							<label className="block space-y-1">
								<span className="font-medium">Cache folder</span>
								<input
									className="input input-bordered w-full"
									placeholder="System temporary folder"
									value={settings.directory ?? ""}
									onChange={(e) => update({ directory: e.target.value })}
								/>
							</label>
							<p className="tube-muted text-sm">
								Choose a writable server folder outside the game shares. Idle games are evicted
								automatically. Packing and disc reconstruction need additional temporary space.
							</p>
						</fieldset>
					</>
				)}
			</div>
		</>
	);
}
