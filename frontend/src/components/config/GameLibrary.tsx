import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Folder, FolderOpen, Plus, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useConfirm } from "../../contexts/ModalContext";
import { useGameLibrary } from "../../hooks/useWorkspace";
import type { GameDashboard, GameSettings } from "../../types/config";
import { ConfigMiniTabs } from "./ConfigMiniTabs";
import { FolderPickerModal } from "./FolderPickerModal";

export function GameLibrary() {
	const client = useQueryClient();
	const [tab, setTab] = useState<"systems" | "folders" | "options">();
	const [draft, setDraft] = useState<GameSettings>();
	const [picker, setPicker] = useState<"root" | "bios">();
	const [params] = useSearchParams();
	const [review, setReview] = useState(() => params.has("review"));
	const { confirmAction } = useConfirm();
	const query = useGameLibrary(true, tab === "options");
	const save = useMutation({
		mutationFn: (settings: GameSettings) => apiClient.gameLibrary(settings),
		onSuccess: (next: GameDashboard) => {
			client.setQueryData(["game-library"], next);
		},
	});
	const data = query.data;
	useEffect(() => {
		if (save.isSuccess && !data?.running && !data?.failure) {
			setDraft(undefined);
			setTab((previous) => (previous === "options" ? previous : undefined));
			setReview(false);
			save.reset();
		}
	}, [save.isSuccess, data?.running, data?.failure, save.reset]);
	if (!data) return <output>{query.error?.message || "Loading game library…"}</output>;
	const view = tab ?? (data.settings.root ? "systems" : "folders");
	const cfg = draft ?? data.settings;
	const busy = save.isPending || data.running;
	const rootChanged = cfg.root !== data.settings.root;
	const rows = rootChanged ? [] : (data.folders ?? []);
	const mappings = cfg.mappings || {};
	const unresolved = rows.filter((f) => !f.match && !mappings[f.path]).length;
	const shown = rows.filter((f) => !review || (!f.match && !data.settings.mappings?.[f.path]));
	const failure = save.error?.message || query.error?.message || data.failure;
	return (
		<div className="space-y-4">
			<div className="flex flex-wrap items-center justify-between gap-2">
				<span className="tube-muted">
					In Retro, pair once in Settings → Tater Tube Server, then open Game Center.
				</span>
				<Link className="btn" to="/config/players?pair=games">
					<Plus size={16} />
					Pair player
				</Link>
			</div>
			<ConfigMiniTabs
				label="Game library sections"
				tabs={[
					{ id: "systems", label: "Systems", count: unresolved || undefined },
					{ id: "folders", label: "ROM & BIOS folders" },
					{ id: "options", label: "Scanning & covers" },
				]}
				activeTab={view}
				onChange={setTab}
			/>
			<fieldset className="space-y-4" disabled={busy}>
				{view === "folders" && (
					<section className="workspace-panel space-y-4">
						<p className="tube-muted">
							Files stay in place. In Docker, use the folder path inside the container.
						</p>
						{(["root", "bios"] as const).map((key) => (
							<div key={key}>
								<label className="label font-semibold" htmlFor={"game-" + key}>
									{key === "root" ? "ROM folder" : "BIOS folder (optional)"}
								</label>
								<div className="flex gap-2">
									<input
										className="input input-bordered min-w-0 flex-1"
										id={"game-" + key}
										placeholder={key === "root" ? "/media/roms" : "/media/bios"}
										value={cfg[key]}
										onChange={(e) => setDraft({ ...cfg, [key]: e.target.value })}
									/>
									<button className="btn btn-outline" type="button" onClick={() => setPicker(key)}>
										<FolderOpen size={16} /> Browse
									</button>
								</div>
							</div>
						))}
					</section>
				)}
				{view === "options" && (
					<section className="workspace-panel space-y-4">
						<label className="flex items-center gap-3 text-sm">
							<input
								type="checkbox"
								className="toggle toggle-primary"
								checked={cfg.automatic}
								onChange={(e) => setDraft({ ...cfg, automatic: e.target.checked })}
							/>
							Check for changes every 10 minutes
						</label>
						<label className="flex items-center gap-3 text-sm">
							<input
								type="checkbox"
								className="toggle toggle-primary"
								checked={cfg.onlineCovers}
								onChange={(e) =>
									setDraft({
										...cfg,
										onlineCovers: e.target.checked,
										saveCovers: e.target.checked && cfg.saveCovers,
									})
								}
							/>
							<span>
								Look up missing box art on Libretro
								<span className="block text-xs opacity-70">
									For games without local art, the server sends the system and filename without
									the extension to GitHub.
								</span>
							</span>
						</label>
						<label className="flex items-center gap-3 text-sm">
							<input
								type="checkbox"
								className="toggle toggle-primary"
								disabled={!cfg.onlineCovers}
								checked={cfg.saveCovers ?? false}
								onChange={(e) => setDraft({ ...cfg, saveCovers: e.target.checked })}
							/>
							<span>
								Download missing covers and save them with your ROMs
								<span className="block text-xs opacity-70">
									{cfg.onlineCovers
										? "Downloads start after each scan and can run during playback. The ROM folder must be writable. With saving off, covers load as needed."
										: "Turn on Libretro lookup to download covers with your ROMs."}
								</span>
								<code className="mt-1 block break-all text-xs">
									SNES/Tater Tube/covers/Game.png
								</code>
							</span>
						</label>
						{cfg.onlineCovers &&
							(rootChanged ||
								!data.settings.onlineCovers ||
								!!cfg.saveCovers !== !!data.settings.saveCovers) && (
								<p className="tube-muted text-sm">
									Choose Save and scan to apply your cover settings.
								</p>
							)}
					</section>
				)}
				{view === "options" && data.settings.onlineCovers && !rootChanged && data.covers && (
					<GameArtProgress
						stats={data.covers}
						games={data.games}
						saving={!!data.settings.saveCovers}
					/>
				)}
				{data.covers?.error && !rootChanged && (
					<p role="alert" className="alert alert-error [overflow-wrap:anywhere]">
						{data.covers.error} After fixing access, select Save and scan to retry.
					</p>
				)}
				{view === "systems" && !cfg.root && !rootChanged && (
					<section className="workspace-panel space-y-3">
						<p>Choose a ROM folder to match your games to systems.</p>
						<button type="button" className="btn btn-outline" onClick={() => setTab("folders")}>
							Choose a folder
						</button>
					</section>
				)}
				{rootChanged && (
					<p className="text-sm">
						{cfg.root
							? "Scan the new folder to review its system matches. Existing folder overrides will reset."
							: "Saving an empty ROM folder disables sharing. Saves remain on the server."}
					</p>
				)}

				{view === "systems" && !rootChanged && data.settings.root && (
					<>
						<div className="grid grid-cols-3 gap-3">
							{[
								[data.games, "Games"],
								[data.biosCount, "BIOS files"],
								[unresolved, "Need review"],
							].map(([value, label]) => (
								<div className="workspace-panel" key={label}>
									<strong className="block text-xl">{value.toLocaleString()}</strong>
									<small className="tube-muted">{label}</small>
								</div>
							))}
						</div>
						<section className="workspace-panel">
							<div className="flex flex-wrap items-center justify-between gap-2">
								<h2 className="font-semibold text-base">Match folders to systems</h2>
								<label className="tube-actions text-sm">
									<input
										type="checkbox"
										className="checkbox checkbox-sm"
										checked={review}
										onChange={(e) => setReview(e.target.checked)}
									/>
									Needs review only
								</label>
							</div>
							<p className="tube-muted mt-2">
								Match the system folder once. Games in its subfolders use the same system. Choose
								Ignore to leave a folder out.
							</p>
							{data.skipped > 0 && (
								<p className="tube-muted">
									{data.skipped} files skipped due to missing tracks, unmatched folders or
									unsupported formats.
								</p>
							)}
							<div className="mt-3 max-h-[55vh] overflow-auto">
								{!shown.length && (
									<p className="py-4">
										{review ? "All folders have been reviewed." : "No ROM folders found."}
									</p>
								)}
								{shown.map((f) => (
									<div key={f.path} className="tube-item tube-mapping">
										<span className="tube-symbol">
											<Folder />
										</span>
										<span className="flex-1">
											<strong>{f.path === "." ? "ROM root" : f.path}</strong>
											<small>
												{f.count.toLocaleString()} {f.count === 1 ? "file" : "files"}{" "}
												{!f.match && !mappings[f.path] && (
													<span className="text-primary"> · Needs review</span>
												)}
											</small>
										</span>
										<ArrowRight size={15} />
										<select
											className="select select-bordered w-60 max-w-full"
											aria-label={"System for " + f.path}
											value={mappings[f.path] || ""}
											onChange={(e) => {
												const next = { ...mappings };
												if (e.target.value) next[f.path] = e.target.value;
												else delete next[f.path];
												setDraft({ ...cfg, mappings: next });
											}}
										>
											<option value="">
												{f.match
													? "Auto · " +
														(data.systems.find((s) => s.id === f.match)?.label ?? "Ignore")
													: "Choose a system"}
											</option>
											<option value="ignore">Ignore</option>
											{data.systems.map((s) => (
												<option key={s.id} value={s.id}>
													{s.label}
												</option>
											))}
										</select>
									</div>
								))}
							</div>
						</section>
					</>
				)}
				<div className="tube-actions workspace-panel">
					<button
						type="button"
						className="btn btn-primary"
						disabled={!cfg.root && !data.settings.root}
						onClick={async () => {
							if (
								rootChanged &&
								data.settings.root &&
								!(await confirmAction(
									cfg.root ? "Change ROM folder?" : "Disable game sharing?",
									cfg.root
										? "Your folder assignments will reset when you change the ROM folder. Your files will stay in place."
										: "Paired players will no longer see this library. Saved games will stay on the server.",
									{
										type: "warning",
										confirmText: cfg.root ? "Change and scan" : "Disable sharing",
									},
								))
							)
								return;
							const next = { ...cfg, mappings: rootChanged ? {} : mappings };
							setDraft(next);
							save.mutate(next);
						}}
					>
						<RefreshCw size={16} className={busy ? "animate-spin" : ""} />
						{busy ? "Scanning…" : cfg.root ? "Save and scan" : "Disable library"}
					</button>
					{draft && (
						<button type="button" className="btn btn-ghost" onClick={() => setDraft(undefined)}>
							Reset form
						</button>
					)}
					<output className="text-base-content/70 text-sm">
						{data.scanned && !data.scanned.startsWith("0001")
							? "Last scan " + new Date(data.scanned).toLocaleString()
							: ""}
					</output>
				</div>
				{failure && (
					<p className="alert alert-error" role="alert">
						{failure}
					</p>
				)}
			</fieldset>
			{picker && (
				<FolderPickerModal
					open
					initialPath={cfg[picker]}
					onClose={() => setPicker(undefined)}
					onSelect={(value) => {
						setDraft({ ...cfg, [picker]: value });
						setPicker(undefined);
					}}
				/>
			)}
		</div>
	);
}

function GameArtProgress({
	stats,
	games,
	saving,
}: {
	stats: NonNullable<GameDashboard["covers"]>;
	games: number;
	saving: boolean;
}) {
	const { local, eligible, found, missing, failed, active, current, lastFound } = stats;
	const checked = found + missing + failed;
	const remaining = Math.max(eligible - checked, 0);
	const unsupported = Math.max(games - local - eligible, 0);
	const status = active
			? active > 1
				? "Checking " + active + " covers"
				: "Checking “" + current + "”"
			: !games
				? "Scan your ROM folder to get started."
				: !eligible
					? "No games need a Libretro lookup."
					: !remaining
						? "All eligible games checked."
						: stats.downloading
							? "Checking for missing covers…"
							: saving
								? "Choose Save and scan to check for missing covers."
								: "Covers load when needed.";
	return (
		<section className="workspace-panel space-y-3" aria-label="Game art">
			<div className="flex flex-wrap items-center justify-between gap-2">
				<h2 className="font-semibold">Game art</h2>
				<span className="tube-muted text-sm">
					{(local + (saving ? found : 0)).toLocaleString()} of {games.toLocaleString()} games have
					local art
				</span>
			</div>
			<output className="flex min-w-0 items-center gap-2 text-sm [overflow-wrap:anywhere]">
				{(stats.downloading || active > 0) && (
					<RefreshCw size={15} className="shrink-0 motion-safe:animate-spin" />
				)}
				{status}
			</output>
			{eligible > 0 && (
				<>
					<div>
						<progress
							className="progress progress-primary w-full"
							aria-label="Games checked for covers"
							max={eligible}
							value={checked}
						/>
						<p className="tube-muted text-xs">
							{checked.toLocaleString()} of {eligible.toLocaleString()} eligible games checked since
							the last scan.
						</p>
					</div>
					<div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
						{(
							[
								[saving ? "Saved" : "Found", found],
								["No match", missing],
								["Failed", failed],
								["Unchecked", remaining],
							] as const
						).map(([label, count]) => (
							<div key={label} className="rounded-lg bg-base-content/5 p-3">
								<strong className="block text-lg tabular-nums">{count.toLocaleString()}</strong>
								<span className="tube-muted text-xs">{label}</span>
							</div>
						))}
					</div>
					{lastFound && (
						<p className="tube-muted text-sm [overflow-wrap:anywhere]">
							{saving ? "Last saved" : "Last found"} · {lastFound}
						</p>
					)}
					{failed > 0 && !stats.error && (
						<p className="alert alert-warning">
							Some covers couldn’t be downloaded.{" "}
							{saving ? "Select Save and scan to retry." : "Open those games again to retry."}
						</p>
					)}
				</>
			)}
			{unsupported > 0 && (
				<p className="tube-muted text-xs">
					Libretro lookup is unavailable for {unsupported.toLocaleString()}{" "}
					{unsupported === 1 ? "game" : "games"} without local art.
				</p>
			)}
		</section>
	);
}
