import {
	ArrowDown,
	ArrowLeft,
	ArrowUp,
	ChartNoAxesColumn,
	ChevronRight,
	Download,
	File,
	HardDrive,
	Info,
	Package,
	Search,
	ShieldCheck,
	Trash2,
	Undo2,
	Upload,
} from "lucide-react";
import { SystemIcon } from "./TaterPakSystemIcon";
import "./TaterPakManager.css";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useConfirm } from "../../contexts/ModalContext";
import { packingMode } from "../../lib/taterpak";
import type {
	GameDashboard,
	ManagedGame,
	SystemStorage,
	TaterPakSettings,
} from "../../types/config";

export function bytes(n: number) {
	const value = Math.abs(n);
	const unit = value < 1024 ? 0 : Math.min(4, Math.floor(Math.log(value) / Math.log(1024)));
	return `${(n / 1024 ** unit).toLocaleString(undefined, { maximumFractionDigits: 2 })} ${["B", "KiB", "MiB", "GiB", "TiB"][unit]}`;
}

function percentage(saved: number, original: number) {
	return Number(((100 * saved) / original).toFixed(1));
}

type Action = "manage" | "restore" | "discard";

export function TaterPakManager({
	data,
	settings,
	dirty,
	visible,
	backupsOnly = false,
}: {
	data: GameDashboard;
	settings: TaterPakSettings;
	dirty: boolean;
	visible: boolean;
	backupsOnly?: boolean;
}) {
	const client = useQueryClient();
	const { confirmAction } = useConfirm();
	const [system, setSystem] = useState("*");
	const anchor = useRef<HTMLHeadingElement>(null);
	const saved = useRef({ id: "", y: 0 });
	const initial = { q: "", filter: "all", sort: "", asc: true };
	const [overview, setOverview] = useState(initial);
	const [detail, setDetail] = useState(initial);
	const [page, setPage] = useState(0);
	const tools = useRef<HTMLDivElement>(null);
	const keysPicker = useRef<HTMLInputElement>(null);
	const current = data.storage?.find((r) => r.system === system);
	const rows = (data.storage ?? []).filter((r) => !backupsOnly || r.backups > 0);
	const view = current ? detail : overview;
	const change = (patch: Partial<typeof view>) => {
		(current ? setDetail : setOverview)({ ...view, ...patch });
		setPage(0);
	};
	const sum = (key: keyof Omit<SystemStorage, "system">) =>
		current ? current[key] : rows.reduce((s, r) => s + r[key], 0);
	const original = sum("original");
	const compressed = sum("compressed");
	const savings = original - compressed;
	const backups = sum("backupBytes");
	const backupCount = sum("backups");
	const restoreCount = backupsOnly ? backupCount : sum("managed");
	const eligible = sum("eligible");
	const packed = sum("packed");
	const label = (id: string) => data.systems.find((s) => s.id === id)?.label ?? id;
	const searchLabel = current ? (backupsOnly ? "Search backups" : "Search games") : "Search systems";
	const games = useQuery({
		queryKey: ["managed-games", data.settings.root, system, data.packingRevision],
		queryFn: () => apiClient.managedGames(system),
		enabled: visible && !!current && !data.packing.running,
	});
	const action = useMutation({
		mutationFn: ({
			type,
			target,
			revision,
			item,
			remove,
		}: {
			type: Action;
			target: string;
			revision: string;
			item?: ManagedGame;
			remove: boolean;
		}) =>
			apiClient.manageGames(type, target, revision, {
				id: item?.id,
				deleteOriginals: remove,
				backupsOnly: backupsOnly && type === "restore",
			}),
		onSuccess: (result) => client.setQueryData(["game-library"], result),
		onError: () => client.invalidateQueries({ queryKey: ["game-library"] }),
	});
	const uploadKeys = useMutation({
		mutationFn: (file: File) => apiClient.uploadSwitchKeys(file),
		onSuccess: (result) => client.setQueryData(["game-library"], result),
	});
	const busy = data.packing.running || action.isPending || uploadKeys.isPending;
	const ready =
		!busy &&
		!dirty &&
		!data.saving &&
		!!data.packingRevision &&
		data.taterpakAvailable &&
		!settings.disabled;
	const run = async (type: Action, item?: ManagedGame) => {
		const count = item
			? 1
			: type === "manage"
				? eligible
				: type === "restore"
					? restoreCount
					: backupCount;
		const noun = backupsOnly ? "backup" : "game";
		const subject = item
			? `${item.title} (${item.name})`
			: `${count.toLocaleString()} ${noun}${count === 1 ? "" : "s"} · ${current ? label(system) : "all systems"}`;
		const irreversible = type === "discard" || (type === "manage" && settings.deleteOriginals);
		const title =
			type === "manage"
				? "Pack games"
				: type === "restore"
					? backupsOnly
						? "Restore from backup"
						: "Restore originals"
					: item
						? "Delete backup"
						: "Delete system backups";
		const message =
			type === "manage"
				? `Wait for file transfers to finish before packing. Each verified archive replaces the original in the library, even if it uses more space. ${settings.deleteOriginals ? "The originals will be permanently deleted." : "Originals stay in the hidden backup folder until you restore or delete them."}`
				: type === "restore"
					? backupsOnly
						? "Each original backup returns to the library. The server removes its .tpak after verification. Existing files are never overwritten."
						: "Each .tpak is removed only after the restored game files pass verification. Existing files are never overwritten." +
							(current?.system === "xbox"
								? " Without a backup, expanded CSOs restore as ISO files."
								: "")
					: `The server will verify each .tpak before permanently deleting ${item ? "its original backup" : "these original backups"}. The .tpak files stay in the library.`;
		if (
			await confirmAction(`${title} · ${subject}?`, message, {
				type: "warning",
				confirmText: title,
				confirmButtonClass: type === "discard" ? "btn-error" : undefined,
				verificationText: irreversible ? "DELETE" : undefined,
			})
		) {
			action.mutate({
				type,
				target: current?.system ?? "*",
				revision: data.packingRevision,
				item,
				remove: !!settings.deleteOriginals,
			});
		}
	};
	function select(id: string, row: HTMLButtonElement) {
		saved.current = { id: row.id, y: window.scrollY };
		setSystem(id);
		setDetail(initial);
		setPage(0);
		action.reset();
		requestAnimationFrame(() => {
			anchor.current?.focus({ preventScroll: true });
			anchor.current?.closest(".pak-manager")?.scrollIntoView({ block: "start" });
		});
	}
	function toOverview() {
		setSystem("*");
		action.reset();
		requestAnimationFrame(() => {
			document.getElementById(saved.current.id)?.focus({ preventScroll: true });
			window.scrollTo(0, saved.current.y);
		});
	}
	if (!visible) return null;
	if (!data.settings.root)
		return (
			<p className="workspace-panel tube-muted">
				Choose a ROM folder in{" "}
				<Link className="link link-primary" to="/config/game_library">
					Game library
				</Link>{" "}
				{backupsOnly ? "to view its backups." : "to manage games by system."}
			</p>
		);
	const matches = (s: string) => s.toLowerCase().includes(view.q.trim().toLowerCase());
	const direction = view.asc ? 1 : -1;
	const list = rows.filter(
		(r) => matches(`${label(r.system)} ${r.system}`) && (view.filter === "all" || r.eligible > 0),
	);
	const val = (r: SystemStorage) =>
		view.sort === "saved"
			? r.original - r.compressed
			: r[view.sort as keyof Omit<SystemStorage, "system">];
	if (view.sort)
		list.sort(
			(a, b) =>
				direction *
				(view.sort === "name" ? label(a.system).localeCompare(label(b.system)) : val(a) - val(b)),
		);
	const all = games.data ?? [];
	const filtered = all.filter(
		(g) =>
			(!backupsOnly || g.backup) &&
			matches([g.title, g.region, g.name].join(" ")) &&
			(view.filter === "all" || (view.filter === "packed" ? g.packed : !g.packed)),
	);
	const size = (g: ManagedGame) => (g.packed && !backupsOnly ? g.stored : g.original);
	if (view.sort)
		filtered.sort(
			(a, b) =>
				direction * (view.sort === "name" ? a.title.localeCompare(b.title) : size(a) - size(b)),
		);
	const pageSize = 20;
	const pages = Math.max(1, Math.ceil(filtered.length / pageSize));
	const position = Math.min(page, pages - 1);
	const move = (n: number) => {
		setPage(n);
		tools.current?.scrollIntoView({ block: "start" });
	};
	const sort = (key: string, title: string, cls = "") => (
		<button
			type="button"
			className={`pak-button ${cls}`}
			onClick={() => change({ sort: key, asc: view.sort === key ? !view.asc : key === "name" })}
		>
			{title}
			{view.sort === key && (view.asc ? <ArrowUp /> : <ArrowDown />)}
		</button>
	);
	const tab = (key: string, title: string, count: number) => (
		<button
			type="button"
			className="pak-button"
			aria-pressed={view.filter === key}
			onClick={() => change({ filter: key })}
		>
			{title}
			<span>{count}</span>
		</button>
	);
	const empty = (
		<div className="pak-empty">
			<strong>
				{view.q || view.filter !== "all"
					? "No matches"
					: backupsOnly
						? data.running && !data.packingRevision
							? "Scanning for backups…"
							: "No backups found"
						: "No games found"}
			</strong>
			{(view.q || view.filter !== "all") && (
				<p>
					<button
						type="button"
						className="pak-button pak-ghost"
						onClick={() => change({ filter: "all", q: "" })}
					>
						Clear filters
					</button>
				</p>
			)}
		</div>
	);
	const card = (icon: ReactNode, title: string, amount: number, desc: string, delta?: number) => (
		<div className="pak-stat">
			<div className="pak-statTitle">
				{icon}
				{title}
			</div>
			<strong className={delta && delta > 0 ? "pak-green" : ""}>{bytes(amount)}</strong>
			{delta !== undefined && delta > 0 && <em>{delta}%</em>}
			<small>{desc}</small>
		</div>
	);
	const download = (g: ManagedGame, format: "tpak" | "rom") => {
		const godArchives = format === "tpak" && system === "xbox360" && g.files > 1;
		let kind = "ROM";
		let description = "a ROM";
		if (format === "tpak") {
			kind = godArchives ? "TPAK ZIP" : ".tpak";
			description = godArchives ? "a ZIP containing the GoD TPAK members" : ".tpak";
		} else if (g.files > 1) {
			kind = "ZIP";
			description = `a ZIP containing ${g.files} files`;
		}
		const title = `Download ${g.title} as ${description}`;
		return (
			<a
				className="pak-button"
				aria-label={title}
				title={title}
				download
				href={apiClient.gameDownload(g.id, format)}
			>
				<Download />
				{kind}
			</a>
		);
	};
	return (
		<section
			className="pak-manager"
			data-detail={!!current}
			data-backups={backupsOnly}
			aria-label={backupsOnly ? "TaterPak backups" : "TaterPak systems"}
		>
			{current && (
				<button type="button" className="pak-button pak-back" onClick={toOverview}>
					<ArrowLeft />
					{backupsOnly ? "Back to backups" : "Back to systems"}
				</button>
			)}
			<div className="pak-heading">
				<div className="pak-titlevar">
					{current && <SystemIcon id={system} />}
					<div>
						<h2 ref={anchor} tabIndex={-1}>
							{current ? label(system) : backupsOnly ? "Backups" : "Systems"}
						</h2>
						<p>
							{!current && `${rows.length} ${rows.length === 1 ? "system" : "systems"} · `}
							{backupsOnly ? (
								<>
									{backupCount.toLocaleString()} {backupCount === 1 ? "backup" : "backups"} ·{" "}
									{bytes(backups)}
								</>
							) : (
								<>
									{sum("games").toLocaleString()} games · {packed.toLocaleString()} packed ·{" "}
									{eligible.toLocaleString()} ready to pack
								</>
							)}
						</p>
					</div>
				</div>
				<div className="pak-actions">
					{current && (
						<button
							type="button"
							className="pak-button"
							disabled={!ready || !restoreCount}
							onClick={() => run("restore")}
						>
							<Undo2 />
							{backupsOnly ? "Restore backups" : "Restore all"} ({restoreCount.toLocaleString()})
						</button>
					)}
					{backupsOnly ? (
						current && (
							<button
								type="button"
								className="pak-button pak-danger"
								disabled={!ready || !backupCount}
								onClick={() => run("discard")}
							>
								<Trash2 />
								Delete system backups
							</button>
						)
					) : (
						<button
							type="button"
							className="pak-button pak-primary"
							disabled={!ready || !eligible}
							onClick={() => run("manage")}
						>
							<Package />
							{current ? `Pack remaining (${eligible})` : "Pack all systems"}
						</button>
					)}
				</div>
			</div>
			{!backupsOnly && current?.system === "switch" && (
				<div className="mt-3 space-y-2 text-sm">
					<div className="flex flex-wrap items-center gap-3">
						<input
							ref={keysPicker}
							type="file"
							accept=".keys"
							aria-label="Switch prod.keys file"
							hidden
							onChange={(event) => {
								const file = event.currentTarget.files?.[0];
								event.currentTarget.value = "";
								if (file) uploadKeys.mutate(file);
							}}
						/>
						<button
							type="button"
							className="pak-button"
							disabled={busy}
							onClick={() => keysPicker.current?.click()}
						>
							<Upload />
							{uploadKeys.isPending ? "Uploading…" : "Upload prod.keys"}
						</button>
						<output className="tube-muted">
							{uploadKeys.isSuccess
								? "Keys file saved"
								: data.switchKeysReady
									? "Keys file configured"
									: "A keys file is required for Switch packing"}
						</output>
					</div>
					{uploadKeys.error && (
						<p role="alert" className="alert alert-error">
							{uploadKeys.error.message}
						</p>
					)}
					<p className="tube-muted">
						Switch uses Fast load with 32 MiB TPAK blocks. NSZ and XCZ expand to NSP and XCI before
						packing. When backups are enabled, Restore originals returns the original NSZ or XCZ.
					</p>
				</div>
			)}
			{!backupsOnly && current?.system === "switch2" && (
				<p className="tube-muted mt-3 text-sm">
					Switch 2 uses Fast load with 32 MiB TPAK blocks. The original NUP is restored
					byte-for-byte.
				</p>
			)}
			{!backupsOnly && current?.system === "3do" && (
				<p className="tube-muted mt-3 text-sm">3DO uses Fast load with 32 MiB TPAK blocks.</p>
			)}
			{!backupsOnly && current?.system === "xbox" && (
				<p className="tube-muted mt-3 text-sm">
					Supported Stellar CSOs are expanded to ISO before packing. With backups enabled, the
					original CSO is kept and restored; without a backup, restore gives ISO.
				</p>
			)}
			{!backupsOnly && current?.system === "gamecube" && (
				<p className="tube-muted mt-3 text-sm">
					NKit ISOs are packed in their supplied format and restore byte for byte.
				</p>
			)}
			{!backupsOnly && settings.deleteOriginals && (
				<p className="alert alert-warning mt-3 text-sm">
					New conversions permanently delete originals after verification.
				</p>
			)}
			{action.error && (
				<p role="alert" className="alert alert-error">
					{action.error.message}
				</p>
			)}
			{!backupsOnly && (
				<div className="pak-stats">
					{card(
						<File />,
						"Original size",
						original,
						`${packed.toLocaleString()} packed ${packed === 1 ? "game" : "games"}`,
					)}
					{card(<Package />, "Compressed", compressed, "Archive size on disk")}
					{card(
						<ChartNoAxesColumn />,
						savings < 0 ? "Space added" : "Space saved",
						Math.abs(savings),
						"Before backups",
						original ? percentage(savings, original) : 0,
					)}
					{card(
						<HardDrive />,
						backups > savings ? "Extra space used" : "Net savings",
						Math.abs(savings - backups),
						`${bytes(backups)} in backups`,
					)}
				</div>
			)}
			<div className="pak-tools" ref={tools}>
				{!backupsOnly && (
					<div className="pak-tabs">
						{current ? (
							<>
								{tab("all", "All games", current.games)}
								{tab("packed", "Packed", current.packed)}
								{tab("raw", "Unpacked", current.games - current.packed)}
							</>
						) : (
							<>
								{tab("all", "All systems", rows.length)}
								{tab("ready", "Ready to pack", rows.filter((r) => r.eligible).length)}
							</>
						)}
					</div>
				)}
				<label>
					<Search />
					<input
						type="search"
						value={view.q}
						aria-label={searchLabel}
						placeholder={searchLabel}
						onChange={(e) => change({ q: e.target.value })}
					/>
				</label>
			</div>
			{!backupsOnly && current && (
				<p className="pak-notice">
					<Info />
					Downloads leave the library unchanged. Restore replaces the .tpak with verified game
					files.
				</p>
			)}
			<div className="pak-list">
				{!current ? (
					list.length ? (
						<>
							<div className="pak-sysrow pak-labels">
								{sort("name", "System")}
								{backupsOnly ? (
									<>
										{sort("backups", "Backups")}
										{sort("backupBytes", "Size")}
									</>
								) : (
									<>
										{sort("packed", "Packed")}
										{sort("original", "Original", "pak-before")}
										{sort("compressed", "Compressed", "pak-after")}
										{sort("saved", "Saved")}
										{sort("backups", "Backups", "pak-bk")}
									</>
								)}
							</div>
							{list.map((r) => {
								const value = r.original - r.compressed;
								return (
									<button
										type="button"
										key={r.system}
										id={`pak-${backupsOnly ? "backup" : "system"}-row-${r.system}`}
										className="pak-button pak-sysrow"
										onClick={(e) => select(r.system, e.currentTarget)}
									>
										<span className="pak-sysname">
											<SystemIcon id={r.system} />
											{label(r.system)}
										</span>
										{backupsOnly ? (
											<>
												<span className="pak-count">{r.backups.toLocaleString()}</span>
												<span className="pak-size">{bytes(r.backupBytes)}</span>
											</>
										) : (
											<>
												<span className="pak-count">
													<b>{r.packed}</b> / {r.games}
													<span className="pak-progress">
														<i
															className={r.games === r.packed ? "pak-full" : ""}
															style={{ width: `${(100 * r.packed) / Math.max(1, r.games)}%` }}
														/>
													</span>
												</span>
												<span className="pak-before pak-size">{bytes(r.original)}</span>
												<span className="pak-after pak-size">{bytes(r.compressed)}</span>
												<span className={`pak-size ${value > 0 ? "pak-saved" : "pak-dim"}`}>
													{bytes(value)}
													{!!r.original && (
														<span className="pak-sub">{percentage(value, r.original)}%</span>
													)}
												</span>
												<span className="pak-bk">
													{r.backups ? (
														<>
															<b>
																{r.backups} {r.backups === 1 ? "game" : "games"}
															</b>
															<span className="pak-sub">{bytes(r.backupBytes)}</span>
														</>
													) : (
														"None"
													)}
												</span>
											</>
										)}
										<ChevronRight className="pak-chev" />
									</button>
								);
							})}
						</>
					) : (
						empty
					)
				) : games.error ? (
					<p className="pak-empty" role="alert">
						{games.error.message}
					</p>
				) : !games.data ? (
					<div className="pak-empty">{busy ? "Updating games…" : "Loading games…"}</div>
				) : !filtered.length ? (
					empty
				) : (
					<>
						<div className="pak-gamerow pak-labels">
							{sort("name", "Game")}
							{sort("size", backupsOnly ? "Backup size" : "File size")}
							{backupsOnly ? (
								<span className="text-right">Actions</span>
							) : (
								<>
									<div>Storage</div>
									<div className="pak-downloadcell">
										<span>Download</span>
										<span>Library</span>
									</div>
								</>
							)}
						</div>
						{filtered.slice(position * pageSize, (position + 1) * pageSize).map((g) => (
							<div className="pak-gamerow" key={g.id}>
								<div className="pak-game">
									{g.title}
									<span className="pak-sub">
										{g.region && `${g.region} · `}
										{g.name}
										{g.files > 1 && ` · ${g.files} files`}
									</span>
								</div>
								<div className="pak-sizes">
									{bytes(size(g))}
									{!backupsOnly && g.packed && (
										<span className="pak-sub">From {bytes(g.original)}</span>
									)}
								</div>
								{!backupsOnly && (
									<div className={`pak-state ${g.packed ? "" : "pak-raw"}`}>
										{g.backup ? <ShieldCheck /> : g.packed ? <Package /> : <File />}
										{g.backup
											? "Backup kept"
											: g.packed
												? "Archive only"
											: g.converted
												? "GoD ready"
												: g.eligible
												? system === "xbox360" && g.name.toLowerCase().endsWith(".iso")
													? "ISO → GoD → TPAK"
													: "Unpacked"
													: system === "xbox360" && g.name.toLowerCase().endsWith(".iso")
												? "Converter unavailable"
														: g.name.toLowerCase().endsWith(".cso")
															? "CSO compressed"
															: "Ineligible"}
									</div>
								)}
								<div className="pak-actions">
									{!backupsOnly && (
										<>
											{g.packed && download(g, "tpak")}
											{download(g, "rom")}
										</>
									)}
									{g.packed ? (
										<button
											type="button"
											className="pak-button pak-restore"
											aria-label={`Restore ${g.title}`}
											disabled={!ready}
											onClick={() => run("restore", g)}
										>
											<Undo2 />
											Restore
										</button>
									) : (
										g.eligible && (
											<button
												type="button"
												className="pak-button pak-restore"
												aria-label={`Pack ${g.title}`}
												disabled={!ready}
												onClick={() => run("manage", g)}
											>
												<Package />
												Pack
											</button>
										)
									)}
									{backupsOnly && (
										<button
											type="button"
											className="pak-button pak-danger"
											aria-label={`Delete backup for ${g.title}`}
											disabled={!ready}
											onClick={() => run("discard", g)}
										>
											<Trash2 />
											Delete backup
										</button>
									)}
								</div>
							</div>
						))}
					</>
				)}
			</div>
			{(!backupsOnly || pages > 1) && (
				<div className="pak-footer">
					{!backupsOnly && (
						<div className="pak-footnote">
							{current ? (
								<>
									{current.lifetimeSaved < 0 ? "Lifetime space added" : "Lifetime savings"} ·{" "}
									{bytes(Math.abs(current.lifetimeSaved))} · {current.restores} restored
								</>
							) : (
								<>
									Select a system to manage its games. Sizes include packed games only.{" "}
									{packingMode(settings)} ·{" "}
									{settings.deleteOriginals ? "Delete originals" : "Keep hidden backups"}
								</>
							)}
						</div>
					)}
					{current && pages > 1 && (
						<div className="pak-actions">
							<button
								type="button"
								className="pak-button"
								disabled={!position}
								onClick={() => move(position - 1)}
							>
								Previous
							</button>
							Page {position + 1} of {pages}
							<button
								type="button"
								className="pak-button"
								disabled={position + 1 >= pages}
								onClick={() => move(position + 1)}
							>
								Next
							</button>
						</div>
					)}
				</div>
			)}
		</section>
	);
}
