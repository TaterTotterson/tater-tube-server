import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Folder, RefreshCw } from "lucide-react";
import { useState } from "react";
import { apiClient } from "../../api/client";
import { validConnectXIP } from "../../lib/connectx";
import { validMiSTerPassword } from "../../lib/mister";
import type { GameShareSettings } from "../../types/config";
import { MiSTerSetup } from "./MiSTerSetup";
import { SystemIcon } from "./TaterPakSystemIcon";

export function GameSharing({
	service,
}: {
	service: "netiso" | "mister" | "xbox360" | "rom-share";
}) {
	const mister = service === "mister";
	const connectX = service === "xbox360";
	const roms = service === "rom-share";
	const name = roms ? "ROM library" : mister ? "MiSTer" : connectX ? "Xbox 360" : "Xbox";
	const key = ["game-share", service];
	const folder = roms
		? "/media/roms"
		: mister
			? "/mister/games"
			: connectX
				? "/xbox360/games"
				: "/xbox";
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
				clientIP: connectX ? names.clientIP?.trim() : undefined,
				password: settings.enabled && password ? password : undefined,
			});
		},
		onSuccess: (next) => {
			client.setQueryData(key, next);
			if (mister) setSetupPassword(next.running ? password : "");
			setPassword("");
			setDraft(undefined);
		},
	});
	const saved = query.data;
	if (!saved) return <output>{query.error?.message || "Loading sharing settings…"}</output>;
	const settings = draft ?? saved;
	const problem = save.error?.message || query.error?.message || saved.problem;
	const validName = (name: string) => /^[A-Za-z][A-Za-z0-9_-]{0,30}$/.test(name.trim());
	const addressOK = !connectX || validConnectXIP(settings.clientIP?.trim() ?? "");
	const validPassword = password
		? mister
			? validMiSTerPassword(password)
			: password.length >= 8
		: saved.configured;
	const status = saved.running ? "Running" : saved.enabled ? "Stopped" : "Off";
	const update = (patch: Partial<GameShareSettings>) => {
		setSetupPassword("");
		setDraft({
			enabled: settings.enabled,
			share: settings.share,
			user: settings.user,
			clientIP: settings.clientIP,
			...patch,
		});
		if (!save.isPending) save.reset();
	};
	return (
		<div className="space-y-4">
			<section className="workspace-panel space-y-3">
				<div className="flex flex-wrap items-center justify-between gap-3">
					<h2 className="flex items-center gap-2 font-semibold text-base">
						{roms ? (
							<Folder size={19} />
						) : (
							<SystemIcon id={mister ? "mister" : connectX ? "xbox360" : "xbox"} compact />
						)}
						{roms
							? "ROM Share"
							: mister
								? "MiSTer FPGA"
								: connectX
									? "Xbox 360 · Aurora ConnectX"
									: "Xbox NetISO"}
					</h2>
					<output className={saved.running ? "badge badge-success" : "badge badge-ghost"}>
						{status}
					</output>
				</div>
				<p className="tube-muted">
					{roms
						? "Browse the ROM library over SMB. TaterPak archives appear as playable files, ready to copy to your computer."
						: mister
							? "Load games directly from Tater Tube Server with MiSTer’s CIFS script. This read-only share keeps your ROMs on the server."
							: connectX
								? "Share Xbox 360 games with Aurora’s ConnectX module. The read-only share keeps each Games on Demand package beside its data folder."
								: "Tater Tube Server creates a read-only share so your Xbox can play disc images with Project Stellar. Games stay on the server."}
				</p>
				{connectX && (
					<p className="alert alert-warning text-sm">
						ConnectX uses legacy SMB1. Use a trusted, isolated LAN and reserve an IP for the
						console. Only that address can use this share. Keep port 445 off the internet.
					</p>
				)}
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
				{roms && saved.available && (
					<div className="space-y-2 text-sm">
						<p>
							Mount the Game Library ROM folder at <code>/media/roms</code> and enable TaterMount in
							Docker.
						</p>
						{saved.uploads ? (
							<p>
								Copy ROMs and TPAKs directly into their system folders. Wait for transfers to finish
								before starting a packing job.
							</p>
						) : (
							<p>Mount the ROM folder with write access to allow uploads.</p>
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
						{mister ? "MiSTer" : connectX ? "Aurora’s Computer Name field" : "Retro and StellarOS"}.
						Keep SMB port 445 on your home network.
					</p>
				)}
			</section>
			{saved.available && (
				<fieldset disabled={save.isPending} className="workspace-panel space-y-4">
					<div className="flex flex-wrap items-center justify-between gap-2">
						<h3 className="flex items-center gap-2 font-semibold">
							<Folder size={17} /> {roms ? "ROM folder" : `${name} game folder`}
						</h3>
						<span className="tube-muted text-sm">
							{saved.folder ? `Mounted at ${folder}` : "Folder needed"}
						</span>
					</div>
					<p className="tube-muted text-sm">
						{roms ? (
							<>
								Set <code>/media/roms</code> as the ROM folder in Game Library.
							</>
						) : mister ? (
							<>
								Map the folder containing your core folders to <code>/mister/games</code> in Docker
								with read-only access. For example, an SNES game should appear at{" "}
								<code>/mister/games/SNES/Demo.sfc</code>. Use the{" "}
								<a
									className="link"
									href="https://mister-devel.github.io/MkDocs_MiSTer/cores/paths/"
									target="_blank"
									rel="noreferrer"
								>
									folder names expected by each core
								</a>
								. Everything in this folder is shared.
							</>
						) : connectX ? (
							<>
								Map the Xbox 360 games folder to <code>/xbox360/games</code> read-only. For
								RetroNAS, use <code>roms/microsoft/xbox360/games</code>. Keep each{" "}
								<code>.data</code> folder next to its package. Everything in this folder is shared.
							</>
						) : (
							<>
								Map only the folder containing your ISO, XISO or CSO games to <code>/xbox</code> in
								Docker. Set access to read-only. The Xbox can read everything in this folder.
							</>
						)}
					</p>
					{settings.enabled && (
						<>
							{connectX && (
								<label className="grid gap-1 font-semibold text-sm">
									Xbox 360 console IP
									<input
										className="input input-bordered w-full max-w-sm"
										autoComplete="off"
										inputMode="decimal"
										maxLength={15}
										placeholder="192.168.1.60"
										value={settings.clientIP ?? ""}
										aria-invalid={!addressOK}
										onChange={(e) => update({ clientIP: e.target.value })}
									/>
									<span className="tube-muted font-normal">
										Use the private IPv4 address shown on your Xbox 360. Give the server a different
										IP.
									</span>
								</label>
							)}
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
									: mister
										? "Use 8–128 letters, digits or . _ @ % + = ! - for the MiSTer password. Save to create your setup file below."
										: connectX
											? "Choose a separate password for Aurora. Sign in under Modules → ConnectX."
											: "Choose a dedicated Xbox password. You’ll enter it once in StellarOS."}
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
									!addressOK ||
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
			{mister && saved.running && !draft && !password && !save.isPending && (
				<MiSTerSetup saved={saved} password={setupPassword} setPassword={setSetupPassword} />
			)}
			{connectX && (
				<section className="workspace-panel space-y-2">
					<h3 className="font-semibold">Connect Aurora</h3>
					<ol className="list-decimal space-y-1 pl-5 text-sm">
						<li>
							Open <strong>Settings → Modules → ConnectX</strong> and enable loading at boot.
						</li>
						<li>
							Enter the server’s LAN IP for Computer Name and <strong>{settings.share}</strong> for
							Share Name. Sign in as <strong>{settings.user}</strong> with the Xbox 360 password.
						</li>
						<li>
							Restart the console. Open <strong>Content → Manage Paths</strong>, add ConnectX and
							scan. Try depth 4 for RetroNAS folders such as <code>retail/Game/00007000</code>.
						</li>
					</ol>
					<p className="tube-muted text-sm">
						Test one game first. GoD launching depends on the console setup. Extracted games with{" "}
						<code>default.xex</code> are the documented RetroNAS layout. ConnectX does not mount ISO
						files.
					</p>
				</section>
			)}
			{service === "netiso" && saved.running && (
				<section className="workspace-panel space-y-2">
					<h3 className="font-semibold">Connect your Xbox once</h3>
					<ol className="list-decimal space-y-1 pl-5 text-sm">
						<li>
							In StellarOS, enable <strong>SMB Filesystem Driver – NetISO</strong> under
							Enhancements. Save and restart.
						</li>
						<li>
							In File Explorer, set <strong>net0</strong> to Tater’s LAN IP and share{" "}
							<strong>{saved.share}</strong>. Sign in as <strong>{saved.user}</strong> with your
							Xbox password.
						</li>
						<li>
							Pair Retro with this server and open <strong>Game Center → Xbox Games</strong>.
						</li>
					</ol>
				</section>
			)}
		</div>
	);
}
