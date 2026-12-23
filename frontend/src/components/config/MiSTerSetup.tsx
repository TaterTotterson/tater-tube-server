import { Download } from "lucide-react";
import { useState } from "react";
import { misterConfig, validMiSTerIP, validMiSTerPassword } from "../../lib/mister";
import type { GameShareSettings } from "../../types/config";

export function MiSTerSetup({
	saved,
	password,
	setPassword,
}: {
	saved: GameShareSettings;
	password: string;
	setPassword: (value: string) => void;
}) {
	const [server, setServer] = useState(() =>
		validMiSTerIP(window.location.hostname) ? window.location.hostname : "",
	);
	const [boot, setBoot] = useState(false);
	const [downloaded, setDownloaded] = useState(false);
	const download = () => {
		const text = misterConfig(server, saved.share, saved.user, password, boot);
		const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
		const link = document.createElement("a");
		link.href = url;
		link.download = "cifs_mount.ini";
		document.body.appendChild(link);
		link.click();
		link.remove();
		window.setTimeout(() => URL.revokeObjectURL(url), 1000);
		setDownloaded(true);
		setPassword("");
	};
	return (
		<section className="workspace-panel space-y-3">
			<h3 className="font-semibold">Connect your MiSTer</h3>
			<p className="tube-muted text-sm">
				Use Tater’s LAN IP without the web port. The setup file contains the password for{" "}
				<strong>{saved.user}</strong> on <strong>{saved.share}</strong>. Keep it private.
			</p>
			<div className="grid gap-3 md:grid-cols-2">
				<label className="grid gap-1 font-semibold text-sm">
					Tater server IP
					<input
						className="input input-bordered w-full"
						inputMode="decimal"
						value={server}
						placeholder="Enter the server’s IPv4 address"
						onChange={(e) => setServer(e.target.value.trim())}
					/>
				</label>
				<label className="grid gap-1 font-semibold text-sm">
					Password for the setup file
					<input
						className="input input-bordered w-full"
						type="password"
						autoComplete="new-password"
						maxLength={128}
						placeholder="Enter your saved MiSTer password"
						value={password}
						onChange={(e) => setPassword(e.target.value)}
					/>
				</label>
			</div>
			{server && !validMiSTerIP(server) && (
				<p role="alert">Enter an IPv4 address without a port.</p>
			)}
			<label className="flex items-center gap-2 text-sm">
				<input
					type="checkbox"
					className="checkbox checkbox-sm"
					checked={boot}
					onChange={(e) => setBoot(e.target.checked)}
				/>
				Connect automatically when MiSTer starts
			</label>
			<div className="tube-actions">
				<button
					type="button"
					className="btn btn-primary"
					disabled={!validMiSTerIP(server) || !validMiSTerPassword(password)}
					onClick={download}
				>
					<Download size={16} /> Download cifs_mount.ini
				</button>
				{downloaded && !password && <output>Setup file created. Copy it to your MiSTer.</output>}
			</div>
			<ol className="list-decimal space-y-1 pl-5 text-sm">
				<li>
					Put the downloaded file next to the official{" "}
					<a
						className="link"
						href="https://github.com/MiSTer-devel/Scripts_MiSTer/blob/master/cifs_mount.sh"
						target="_blank"
						rel="noreferrer"
					>
						cifs_mount.sh
					</a>{" "}
					in <code>/media/fat/Scripts</code>. Back up any previous INI first.
				</li>
				<li>
					On MiSTer, open <strong>Scripts → cifs_mount</strong> and run it once.
				</li>
				<li>
					Open a core and load a game. For SNES, look in <code>/media/fat/cifs/games/SNES</code>.
				</li>
			</ol>
		</section>
	);
}
