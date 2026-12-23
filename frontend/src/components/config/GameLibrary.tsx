import { Archive, Folder, FolderOpen, Plus, RefreshCw } from "lucide-react";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useConfirm } from "../../contexts/ModalContext";
import { useGameSettings } from "../../hooks/useGameSettings";
import { scanIntervals } from "../../lib/taterpak";
import type { GameDashboard, GameSettings } from "../../types/config";
import { ConfigMiniTabs } from "./ConfigMiniTabs";
import { FolderPickerModal } from "./FolderPickerModal";
import { GameSharing } from "./GameSharing";
import { folderSystemIcon, SystemIcon } from "./TaterPakSystemIcon";
import "./TaterPakManager.css";
import "./GameLibrary.css";
import { TaterFoil } from "./TaterFoil";

export function GameLibrary() {
	const [params] = useSearchParams();
	const [tab, setTab] = useState<
		| "systems"
		| "folders"
		| "options"
		| "netiso"
		| "mister"
		| "xbox360"
		| "rom-share"
		| "switch"
		| undefined
	>(
		params.get("section") === "switch"
			? "switch"
			: params.get("section") === "scanning"
				? "options"
				: undefined,
	);
	const [draft, setDraft] = useState<GameSettings>();
	const [picker, setPicker] = useState<"root" | "bios">();
	const [review, setReview] = useState(() => params.has("review"));
	const { confirmAction } = useConfirm();
	const { data, saving, scanStatus, submit, failure } = useGameSettings(
		draft,
		() => {
			setDraft(undefined);
			setTab((previous) =>
				previous === "options" ||
				previous === "netiso" ||
				previous === "mister" ||
				previous === "rom-share" ||
				previous === "switch" ||
				previous === "xbox360"
					? previous
					: undefined,
			);
			setReview(false);
		},
		tab === "options",
	);
	if (!data) return <output>{failure || "Loading game library…"}</output>;
	const view = tab ?? (data.settings.root ? "systems" : "folders");
	const sharing =
		view === "netiso" || view === "mister" || view === "xbox360" || view === "rom-share";
	const cfg = draft ?? data.settings;
	const { hours, minutes } = scanIntervals(cfg);
	const fullScanRunning = data.running && !data.checking;

	const rootChanged = cfg.root !== data.settings.root;
	const rows = rootChanged ? [] : (data.folders ?? []);
	const mappings = cfg.mappings || {};
	const unresolved = rows.filter((f) => !f.match && !mappings[f.path]).length;
	const shown = rows.filter((f) => !review || (!f.match && !data.settings.mappings?.[f.path]));

	const showMatching = view === "systems" && !rootChanged && !!data.settings.root;
	const catalogUpdated =
		data.scanned && !data.scanned.startsWith("0001")
			? "Last catalog update " + new Date(data.scanned).toLocaleString()
			: "";
	const scanActions = (
		<>
			<button
				type="button"
				className={showMatching ? "pak-button pak-primary" : "btn btn-primary"}
				disabled={
					saving ||
					(fullScanRunning && !draft) ||
					data.packing?.running ||
					(!cfg.root && !data.settings.root)
				}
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
					await submit({
						...cfg,
						taterpak: data.settings.taterpak,
						mappings: rootChanged ? {} : mappings,
					});
				}}
			>
				<RefreshCw size={16} className={data.running ? "animate-spin" : ""} />
				{saving
					? "Saving…"
					: fullScanRunning && !draft
						? "Scanning…"
						: cfg.root
							? draft
								? "Save and scan"
								: "Scan now"
							: "Disable library"}
			</button>
			{draft && (
				<button
					type="button"
					className={showMatching ? "pak-button" : "btn btn-ghost"}
					onClick={() => setDraft(undefined)}
				>
					Reset form
				</button>
			)}
		</>
	);

	return (
		<div className="space-y-4">
			<div className="flex flex-wrap items-center justify-between gap-2">
				<span className="tube-muted">
					In Retro, pair once in Settings → Tater Tube Server, then open Game Center.
				</span>
				<div className="flex flex-wrap gap-2">
					<Link className="btn" to="/config/taterpak">
						<Archive size={16} /> TaterPak
					</Link>
					<Link className="btn" to="/config/players?pair=games">
						<Plus size={16} />
						Pair player
					</Link>
				</div>
			</div>
			<ConfigMiniTabs
				label="Game library sections"
				tabs={[
					{ id: "systems", label: "Systems", count: unresolved || undefined },
					{ id: "folders", label: "ROM & BIOS folders" },
					{ id: "options", label: "Scanning & covers" },
					{ id: "rom-share", label: "ROM Share", icon: <Folder size={16} /> },
					{ id: "netiso", label: "Xbox NetISO", icon: <SystemIcon id="xbox" compact /> },
					{ id: "xbox360", label: "Xbox 360", icon: <SystemIcon id="xbox360" compact /> },
					{ id: "mister", label: "MiSTer", icon: <SystemIcon id="mister" compact /> },
					{ id: "switch", label: "Switch", icon: <SystemIcon id="switch" compact /> },
				]}
				activeTab={view}
				onChange={setTab}
			/>
			{sharing && (
				<GameSharing
					key={view}
					service={view}
					onFolders={() => setTab("folders")}
					onSystems={() => setTab("systems")}
				/>
			)}
			{view === "switch" && (
				<TaterFoil
					library={data}
					scanStatus={scanStatus}
					failure={failure}
					dirty={!!draft}
					busy={saving || !!data.packing?.running}
					onFolders={() => setTab(data.settings.root ? "systems" : "folders")}
					onAuto={(path) => {
						const mappings = { ...data.settings.mappings };
						delete mappings[path];
						void submit({ ...data.settings, mappings });
					}}
				/>
			)}
			<fieldset className="space-y-4" hidden={sharing || view === "switch"}>
				{scanStatus && <output className="tube-muted text-sm">{scanStatus}</output>}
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
						<h2 className="font-semibold">Scan schedule</h2>
						<label className="flex items-center gap-3 text-sm">
							<input
								type="checkbox"
								className="toggle toggle-primary"
								checked={cfg.automatic}
								onChange={(e) => setDraft({ ...cfg, automatic: e.target.checked })}
							/>
							Schedule library scans
						</label>
						<div className="grid gap-4 sm:grid-cols-2">
							<div>
								<label htmlFor="full-scan-hours" className="label font-semibold">
									Full library scan
								</label>
								<select
									id="full-scan-hours"
									className="select select-bordered w-full"
									value={hours}
									disabled={!cfg.automatic}
									onChange={(e) => setDraft({ ...cfg, fullScanHours: Number(e.target.value) })}
								>
									{Array.from(new Set([1, 3, 6, 12, 24, 48, 168, hours])).map((n) => (
										<option key={n} value={n}>
											{n === 1 ? "Every hour" : `Every ${n} hours`}
											{n === 6 ? " (default)" : ""}
										</option>
									))}
								</select>
								<p className="tube-muted mt-1 text-xs">
									Checks every ROM and BIOS file, including replacements with the same name.
								</p>
							</div>
							<div>
								<label htmlFor="change-check-minutes" className="label font-semibold">
									ROM folder check
								</label>
								<select
									id="change-check-minutes"
									className="select select-bordered w-full"
									value={minutes}
									disabled={!cfg.automatic}
									onChange={(e) => setDraft({ ...cfg, changeCheckMinutes: Number(e.target.value) })}
								>
									{Array.from(new Set([1, 5, 10, 15, 30, 60, minutes])).map((n) => (
										<option key={n} value={n}>
											{n === 1 ? "Every minute" : `Every ${n} minutes`}
											{n === 5 ? " (default)" : ""}
										</option>
									))}
								</select>
								<p className="tube-muted mt-1 text-xs">
									Checks folder timestamps and reads changed folders for new or removed games.
								</p>
							</div>
						</div>
						<p className="tube-muted text-sm">
							Each interval starts when the previous scan or check finishes. A full scan resets both
							timers.
						</p>
						{data.checked && !data.checked.startsWith("0001") && (
							<p className="tube-muted text-xs">
								Last folder check {new Date(data.checked).toLocaleString()}
							</p>
						)}
					</section>
				)}
				{view === "options" && (
					<section className="workspace-panel space-y-4">
						<h2 className="font-semibold">Box art</h2>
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
									For games without local art, the server sends the system and filename without the
									extension to GitHub.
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

				{showMatching && (
					<section className="pak-manager" aria-labelledby="match-systems-heading">
						<div className="pak-heading">
							<div>
								<h2 id="match-systems-heading">Match folders to systems</h2>
								{catalogUpdated && <p>{catalogUpdated}</p>}
							</div>
							<div className="pak-actions">{scanActions}</div>
						</div>
						{failure && (
							<p className="alert alert-error mt-3" role="alert">
								{failure}
							</p>
						)}
						<div className="pak-stats game-match-stats">
							{[
								[data.games, "Games"],
								[data.biosCount, "BIOS files"],
								[unresolved, "Need review"],
							].map(([value, label]) => (
								<div className="pak-stat" key={label}>
									<span className="pak-statTitle">{label}</span>
									<strong>{value.toLocaleString()}</strong>
								</div>
							))}
						</div>
						<div className="game-match-tools">
							<p className="tube-muted">
								Use Auto to detect systems in subfolders. Choose a system to apply it to a whole
								folder. Ignore skips the folder and all its subfolders.
							</p>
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
						{data.skipped > 0 && (
							<p className="tube-muted mb-3">
								{data.skipped} files skipped due to missing tracks, unmatched folders or unsupported
								formats.
							</p>
						)}
						<div className="pak-list">
							{shown.length ? (
								<>
									<div className="game-match-row pak-labels" aria-hidden="true">
										<span>Folder</span>
										<span>System</span>
									</div>
									{shown.map((f) => {
										const assignment = mappings[f.path] || f.match;
										const icon = folderSystemIcon(f.path, data.systems, assignment);
										const name = f.path === "." ? "ROM root" : f.path;
										const previouslyIgnored =
											(data.settings.mappings?.[f.path] || f.match) === "ignore";
										return (
											<div key={f.path} className="game-match-row">
												<div className="pak-sysname">
													{icon ? (
														<SystemIcon id={icon} />
													) : (
														<span className="pak-console game-match-folder-icon" aria-hidden="true">
															<Folder />
														</span>
													)}
													<div className="game-match-folder">
														<strong>{name}</strong>
														<small>
															{assignment === "ignore" ? (
																"Folder and subfolders excluded"
															) : previouslyIgnored ? (
																"Save and scan to check this folder"
															) : (
																<>
																	{f.count.toLocaleString()} {f.count === 1 ? "file" : "files"}
																	{!assignment && (
																		<span className="text-primary"> · Needs review</span>
																	)}
																</>
															)}
														</small>
													</div>
												</div>
												<select
													className="select select-bordered"
													aria-label={"System for " + name}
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
															: "Auto · Detect systems"}
													</option>
													<option value="ignore">Ignore</option>
													{data.systems.map((s) => (
														<option key={s.id} value={s.id}>
															{s.label}
														</option>
													))}
												</select>
											</div>
										);
									})}
								</>
							) : (
								<p className="pak-empty">
									{review ? "All folders have been reviewed." : "No ROM folders found."}
								</p>
							)}
						</div>
					</section>
				)}
				{!showMatching && (
					<div className="tube-actions workspace-panel">
						{scanActions}
						{catalogUpdated && <output className="tube-muted">{catalogUpdated}</output>}
					</div>
				)}
				{!showMatching && failure && (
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
