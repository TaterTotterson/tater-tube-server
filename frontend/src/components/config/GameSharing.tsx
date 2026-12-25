import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Folder, RefreshCw } from "lucide-react";
import { useState } from "react";
import { apiClient } from "../../api/client";
import { validMiSTerPassword } from "../../lib/mister";
import type { GameShareSettings } from "../../types/config";
import { MiSTerSetup } from "./MiSTerSetup";
import { SystemIcon } from "./TaterPakSystemIcon";

export function GameSharing({
	service,
	onFolders,
	onSystems,
}: {
	service: "mister" | "rom-share";
	onFolders: () => void;
	onSystems: () => void;
}) {
	const roms = service === "rom-share";
	const name = roms ? "ROM library" : "MiSTer";
	const key = ["game-share", service];
	const [setupPassword, setSetupPassword] = useState("");
	const client = useQueryClient();
	const [draft, setDraft] = useState<GameShareSettings>();
	const [password, setPassword] = useState("");
	const query = useQuery({
		queryKey: key,
		queryFn: () => apiClient.gameShare(service),
		refetchInterval: 15000,
	});
	const save = useMutation({
		mutationFn: async () => {
			const settings = draft ?? query.data;
			if (!settings) throw new Error("Wait for settings to load.");
			const names = !settings.enabled && query.data ? query.data : settings;
			return apiClient.gameShare(service, {
				enabled: settings.enabled,
				share: names.share.trim(),
				user: names.user.trim(),
				password: settings.enabled && password ? password : undefined,
			});
		},
		onSuccess: (next) => {
			client.setQueryData(key, next);
			if (!roms) setSetupPassword(next.running ? password : "");
			setPassword("");
			setDraft(undefined);
		},
	});
	const saved = query.data;
	if (!saved) return <output>{query.error?.message || "Loading sharing settings…"}</output>;
	const settings = draft ?? saved;
	const problem = save.error?.message || query.error?.message || saved.problem;
	const validName = (name: string) => /^[A-Za-z][A-Za-z0-9_-]{0,30}$/.test(name.trim());
	const validPassword = password
		? roms
			? password.length >= 8
			: validMiSTerPassword(password)
		: saved.configured;
	const status = saved.running ? "Running" : saved.enabled ? "Stopped" : "Off";
	const update = (patch: Partial<GameShareSettings>) => {
		setSetupPassword("");
		setDraft({
			enabled: settings.enabled,
			share: settings.share,
			user: settings.user,
			...patch,
		});
		if (!save.isPending) save.reset();
	};
	return (
		<div className="space-y-4">
			<section className="workspace-panel space-y-3">
				<div className="flex flex-wrap items-center justify-between gap-3">
					<h2 className="flex items-center gap-2 font-semibold text-base">
						{roms ? <Folder size={19} /> : <SystemIcon id="mister" compact />}
						{roms ? "ROM Share" : "MiSTer FPGA"}
					</h2>
					<output className={saved.running ? "badge badge-success" : "badge badge-ghost"}>
						{status}
					</output>
				</div>
				<p className="tube-muted">
					{roms
						? "Browse the ROM library over SMB. TaterPak archives appear as playable files, ready to copy to your computer."
						: "Load games directly from Tater Tube Server with MiSTer’s CIFS script. This read-only share keeps your ROMs on the server."}
				</p>
				{!saved.available && roms ? (
					<>
						<label className="tube-muted flex items-center gap-3">
							<input type="checkbox" className="toggle toggle-primary" disabled />
							Share ROM library over SMB
						</label>
						<output className="alert">Use Tater Tube Server in Docker to enable ROM Share.</output>
					</>
				) : !saved.available ? (
					<output className="alert">
						Game sharing is built into the Tater Tube Server Docker image. Check that you’re running
						the latest image in Server mode.
					</output>
				) : (
					<label className="flex items-center gap-3 font-semibold">
						<input
							type="checkbox"
							className="toggle toggle-primary"
							checked={settings.enabled}
							disabled={save.isPending}
							onChange={(event) => {
								update({ enabled: event.target.checked });
								setPassword("");
							}}
						/>
						{roms ? "Share ROM library over SMB" : `Share ${name} games over SMB`}
					</label>
				)}
				{roms && saved.available && saved.folder && (
					<div className="space-y-2 text-sm">
						{saved.uploads ? (
							<p>
								Copy ROMs and TPAKs directly into their system folders. Wait for transfers to finish
								before starting a packing job.
							</p>
						) : (
							<p>Mount the ROM folder with write access to allow uploads.</p>
						)}
						{saved.discoveryHost && (
							<p>
								On the same LAN, look for <strong>Tater Tube ROM Share</strong> or{" "}
								<code>{saved.discoveryHost}</code> in your file manager’s network view, then open{" "}
								<code>{saved.share}</code>.
							</p>
						)}
						{saved.running && (
							<p>
								Connect at{" "}
								<code>
									smb://{window.location.hostname}/{saved.share}
								</code>{" "}
								with your share login.
							</p>
						)}
					</div>
				)}
				{!roms && (
					<p className="rounded-xl bg-base-200 p-3 text-sm">
						<strong>On Unraid</strong>, edit the Tater Tube Server container. Under Network Type,
						choose <strong>Custom: br0</strong> and give Tater its own fixed LAN IP. Use that IP in{" "}
						MiSTer. Keep SMB port 445 on your home network.
					</p>
				)}
			</section>
			{saved.available && (
				<fieldset disabled={save.isPending} className="workspace-panel space-y-4">
					<div className="flex flex-wrap items-center justify-between gap-2">
						<h3 className="flex items-center gap-2 font-semibold">
							<Folder size={17} /> Game source
						</h3>
						<span className="tube-muted text-sm">
							{saved.library ? "Game Library" : "Dedicated mount · /mister/games"}
						</span>
					</div>
					{saved.library && (
						<p className="tube-muted text-sm">
							{roms ? (
								<>
									Uses your library from{" "}
									<button className="link" type="button" onClick={onFolders}>
										ROM &amp; BIOS folders
									</button>
									.
								</>
							) : (
								<>
									Serves supported systems in MiSTer’s core folders. Review folder matches under{" "}
									<button className="link" type="button" onClick={onSystems}>
										Systems
									</button>
									.
								</>
							)}
						</p>
					)}
					{settings.enabled && (
						<>
							<div className="grid gap-3 md:grid-cols-3">
								<label className="grid gap-1 font-semibold text-sm">
									Share name
									<input
										autoComplete="off"
										className="input input-bordered w-full"
										maxLength={31}
										value={settings.share}
										onChange={(event) => update({ share: event.target.value })}
									/>
								</label>
								<label className="grid gap-1 font-semibold text-sm">
									{name} username
									<input
										autoComplete="off"
										className="input input-bordered w-full"
										maxLength={31}
										value={settings.user}
										onChange={(event) => update({ user: event.target.value })}
									/>
								</label>
								<label className="grid gap-1 font-semibold text-sm">
									{name} password
									<input
										type="password"
										autoComplete="new-password"
										maxLength={128}
										className="input input-bordered w-full"
										value={password}
										placeholder={saved.configured ? "Leave blank to keep" : "At least 8 characters"}
										onChange={(event) => {
											setPassword(event.target.value);
											setSetupPassword("");
											save.reset();
										}}
									/>
								</label>
							</div>
							{(!validName(settings.share) || !validName(settings.user)) && (
								<p className="text-sm">
									Start each name with a letter. Use letters, numbers, underscores and hyphens.
								</p>
							)}
							<p className="tube-muted text-sm">
								{roms
									? "Use this login when connecting to the share from your computer."
									: "Use 8–128 letters, digits or . _ @ % + = ! - for the MiSTer password. Save to create your setup file below."}
							</p>
						</>
					)}
					{problem && (
						<p role="alert" className="alert alert-error">
							{problem}
						</p>
					)}
					<div className="tube-actions">
						<button
							type="button"
							className="btn btn-primary"
							disabled={
								settings.enabled &&
								(!saved.folder ||
									!validPassword ||
									!validName(settings.share) ||
									!validName(settings.user))
							}
							onClick={() => save.mutate()}
						>
							{save.isPending
								? "Saving…"
								: !settings.enabled && saved.enabled
									? "Stop sharing"
									: `Save ${name} settings`}
						</button>
						<button type="button" className="btn btn-ghost" onClick={() => query.refetch()}>
							<RefreshCw size={16} /> Check status
						</button>
						{save.isSuccess && !problem && !draft && (
							<output className="text-sm">Settings saved</output>
						)}
					</div>
				</fieldset>
			)}
			{!roms && saved.running && !draft && !password && !save.isPending && (
				<MiSTerSetup saved={saved} password={setupPassword} setPassword={setSetupPassword} />
			)}
		</div>
	);
}
