import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { useState } from "react";
import { apiClient } from "../../api/client";
import type { FoilSettings, GameDashboard } from "../../types/config";
import { SystemIcon } from "./TaterPakSystemIcon";

const key = ["tater-foil"];

export function TaterFoil({
	library,
	scanStatus,
	failure,
	dirty,
	busy,
	onAuto,
	onFolders,
}: {
	library: GameDashboard;
	scanStatus: string;
	failure?: string;
	dirty: boolean;
	busy: boolean;
	onAuto: (path: string) => void;
	onFolders: () => void;
}) {
	const client = useQueryClient();
	const [draft, setDraft] = useState<FoilSettings>();
	const [password, setPassword] = useState("");
	const query = useQuery({
		queryKey: [...key, library.scanned, library.packingRevision],
		queryFn: () => apiClient.taterFoil(),
		refetchInterval: 15000,
	});
	const save = useMutation({
		mutationFn: (settings: FoilSettings) =>
			apiClient.taterFoil({
				enabled: settings.enabled,
				user: settings.user.trim(),
				retro: settings.retro,
				welcomeMessage:
					settings.welcomeMessage === query.data?.welcomeMessage
						? undefined
						: settings.welcomeMessage,
				password: settings.enabled && password ? password : undefined,
			}),
		onSuccess: async () => {
			await client.invalidateQueries({ queryKey: key });
			setPassword("");
			setDraft(undefined);
		},
	});
	const saved = query.data;
	if (!saved) return <output>{query.error?.message || "Loading Tater Foil…"}</output>;
	const settings = draft ?? saved;
	const update = (change: Partial<FoilSettings>) => {
		save.reset();
		setDraft({
			enabled: settings.enabled,
			user: settings.user,
			retro: settings.retro,
			welcomeMessage: settings.welcomeMessage,
			...change,
		});
	};
	const passwordSize = new TextEncoder().encode(password).length;
	const valid =
		/^[A-Za-z0-9][A-Za-z0-9._-]{0,30}$/.test(settings.user.trim()) &&
		(password ? passwordSize >= 8 && passwordSize <= 72 : saved.configured);
	const native = saved.counts.switch ?? 0;
	const retro = library.systems.filter((s) => s.id !== "switch" && saved.counts[s.id]);
	const retroCount = retro.reduce((n, s) => n + saved.counts[s.id], 0);
	const ignored = library.folders?.filter(
		(folder) =>
			library.settings.mappings?.[folder.path] === "ignore" &&
			(folder.match === "switch" || /(^|\/)(nintendo[ _-]*)?switch$/i.test(folder.path)),
	);
	const { hostname, protocol, port } = window.location;
	const local = ["localhost", "127.0.0.1", "[::1]"].includes(hostname);
	const problem = save.error?.message || query.error?.message || failure;
	return (
		<div className="space-y-4">
			<fieldset className="workspace-panel space-y-4" disabled={save.isPending}>
				<div className="flex flex-wrap items-center justify-between gap-3">
					<h2 className="flex items-center gap-2 font-semibold">
						<SystemIcon id="switch" compact /> Tater Foil
					</h2>
					<output
						className={saved.enabled && saved.ready ? "badge badge-success" : "badge badge-ghost"}
					>
						{saved.enabled ? (saved.ready ? "Running" : "Waiting for library") : "Off"}
					</output>
				</div>
				<p className="tube-muted">
					Browse and download games on your Switch with Tinfoil. The catalog follows your Game
					Library on macOS and Docker.
				</p>
				<label className="flex items-center gap-3 font-semibold">
					<input
						type="checkbox"
						className="toggle toggle-primary"
						checked={settings.enabled}
						onChange={(e) => {
							update({ enabled: e.target.checked });
							setPassword("");
						}}
					/>
					Share games with Switch
				</label>
				{settings.enabled && (
					<>
						<div className="grid gap-4 sm:grid-cols-2">
							<label className="grid gap-1 font-semibold text-sm">
								Username
								<input
									className="input input-bordered w-full"
									autoComplete="off"
									maxLength={31}
									value={settings.user}
									onChange={(e) => update({ user: e.target.value })}
								/>
							</label>
							<label className="grid gap-1 font-semibold text-sm">
								Switch password
								<input
									className="input input-bordered w-full"
									type="password"
									autoComplete="new-password"
									maxLength={72}
									placeholder={
										saved.configured
											? "Leave blank to keep the current password"
											: "Choose a dedicated password"
									}
									value={password}
									onChange={(e) => {
										setPassword(e.target.value);
										save.reset();
									}}
								/>
							</label>
						</div>
						<p className="tube-muted text-sm">
							Use 8–72 bytes for your password. Keep this service on a trusted LAN. HTTP sends your
							login and download links in clear text.
						</p>
						<label className="flex items-center gap-3">
							<input
								type="checkbox"
								className="checkbox checkbox-primary"
								checked={settings.retro}
								onChange={(e) => update({ retro: e.target.checked })}
							/>
							Include compatible RetroArch ROMs
						</label>
					</>
				)}
				<label className="grid gap-1 text-sm">
					<span className="font-semibold">Welcome message</span>
					<textarea
						className="textarea textarea-bordered w-full"
						rows={3}
						maxLength={240}
						value={settings.welcomeMessage ?? ""}
						onChange={(e) => update({ welcomeMessage: e.target.value })}
					/>
					<span className="tube-muted">
						Shown when Tinfoil opens the shop. Clear the field to use the default message.
					</span>
				</label>
				{problem && (
					<p role="alert" className="alert alert-error">
						{problem}
					</p>
				)}
				<div className="flex flex-wrap items-center gap-2">
					<button
						className="btn btn-primary"
						type="button"
						disabled={(!draft && !password) || (settings.enabled && !valid)}
						onClick={() => save.mutate(settings)}
					>
						{save.isPending
							? "Saving…"
							: !settings.enabled && saved.enabled
								? "Stop sharing"
								: "Save settings"}
					</button>
					{draft || password ? (
						<button
							type="button"
							className="btn btn-ghost"
							onClick={() => {
								setDraft(undefined);
								setPassword("");
								save.reset();
							}}
						>
							Cancel
						</button>
					) : (
						<button type="button" className="btn btn-ghost" onClick={() => query.refetch()}>
							<RefreshCw size={15} /> Refresh counts
						</button>
					)}
				</div>
			</fieldset>
			<section className="workspace-panel space-y-3">
				<h3 className="font-semibold">Catalog preview</h3>
				<div className="grid grid-cols-2 gap-3">
					<div className="rounded-xl bg-base-200 p-3">
						<strong className="block text-xl">{native.toLocaleString()}</strong>Switch packages
					</div>
					<div className="rounded-xl bg-base-200 p-3">
						<strong className="block text-xl">{retroCount.toLocaleString()}</strong>RetroArch ROMs
						{!settings.retro && " · Excluded"}
					</div>
				</div>
				<p className="tube-muted text-sm">
					NSP, XCI, NSZ and XCZ files are mapped automatically, including updates and DLC. Tater
					Foil serves packed Switch games and retro ROMs in their original formats.
				</p>
				{scanStatus && <output className="text-sm">{scanStatus}</output>}
				{ignored?.map(({ path }) => (
					<div className="alert flex flex-wrap items-center justify-between" key={path}>
						<span className="min-w-0 flex-1 break-words">
							<strong>{path}</strong> is set to Ignore.
							{dirty
								? " Save or discard your pending library edits first."
								: " Auto will also make detected games available to paired players."}
						</span>
						<button
							type="button"
							className="btn btn-outline btn-sm"
							disabled={dirty || busy}
							onClick={() => onAuto(path)}
						>
							Set to Auto and scan
						</button>
					</div>
				))}
				{!native && !ignored?.length && (
					<button type="button" className="btn btn-outline btn-sm" onClick={onFolders}>
						{library.settings.root ? "Review system mappings" : "Choose a ROM folder"}
					</button>
				)}
				{retro.length > 0 && (
					<details>
						<summary className="cursor-pointer font-semibold text-sm">
							RetroArch systems ({retro.length})
						</summary>
						<ul className="mt-2 grid gap-x-5 gap-y-1 text-sm sm:grid-cols-2">
							{retro.map((s) => (
								<li key={s.id} className="flex justify-between gap-3">
									<span>{s.label}</span>
									<strong>{saved.counts[s.id].toLocaleString()}</strong>
								</li>
							))}
						</ul>
					</details>
				)}
			</section>
			<section className="workspace-panel space-y-3">
				<h3 className="font-semibold">Connect Tinfoil</h3>
				<p className="tube-muted text-sm">
					On your Switch, open <strong>File Browser → New</strong>. Use these values and the
					password you saved above.
				</p>
				<dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 rounded-xl bg-base-200 p-4 text-sm">
					<dt>Protocol</dt>
					<dd>{protocol.slice(0, -1).toUpperCase()}</dd>
					<dt>Host</dt>
					<dd className="break-all">{local ? saved.host || "This computer’s LAN IP" : hostname}</dd>
					<dt>Port</dt>
					<dd>{port || (protocol === "https:" ? "443" : "80")}</dd>
					<dt>Path</dt>
					<dd className="break-all">
						<code>{saved.path}</code>
					</dd>
					<dt>Username</dt>
					<dd>{saved.user}</dd>
					<dt>Title</dt>
					<dd>Tater Foil</dd>
				</dl>
				<p className="tube-muted text-sm">
					Save and reopen the shop after a library scan. Install and configure RetroArch on the
					Switch to see retro games.
				</p>
			</section>
		</div>
	);
}
