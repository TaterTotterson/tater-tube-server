import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Film, Gamepad2, RefreshCw, Tv } from "lucide-react";
import { Link } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useConfirm } from "../../contexts/ModalContext";
import { retroCoverKey, useRetroCovers } from "../../hooks/useRetroCovers";
import type { RetroCoverAction } from "../../types/retroCovers";

const libraries = [
	{ kind: "movie", label: "Movies", icon: Film },
	{ kind: "show", label: "TV shows", icon: Tv },
	{ kind: "game", label: "Games", icon: Gamepad2 },
] as const;

export function RetroCovers() {
	const client = useQueryClient();
	const { confirmAction } = useConfirm();
	const { query, total, progress, detail } = useRetroCovers();
	const save = useMutation({
		mutationFn: (action: RetroCoverAction) => apiClient.retroCovers(action),
		onSuccess: (data) => client.setQueryData(retroCoverKey, data),
	});
	const data = query.data;
	if (!data)
		return query.error ? (
			<p role="alert">{query.error.message}</p>
		) : (
			<output>Loading Retro artwork…</output>
		);
	const error = save.error ?? query.error;
	async function redraw(kind: "movie" | "show" | "game" | "all", title: string) {
		if (
			await confirmAction(
				title,
				"Tater will redraw each cover in this selection. This can take a long time. Retro keeps the current covers until replacements are ready.",
				{
					type: "warning",
					confirmText: "Regenerate",
				},
			)
		)
			save.mutate({ regenerate: kind });
	}
	return (
		<div className="space-y-4">
			<section className="workspace-panel space-y-4">
				<div className="space-y-3">
					<h2 className="font-semibold">Set up pixel art for Retro</h2>
					<ol className="list-decimal space-y-2 pl-5 text-sm">
						<li>
							Install <strong>Tater Tube Core</strong> in Tater and keep Tater running.
						</li>
						<li>
							In <strong>Tater → Images</strong>, enable both <strong>Generate</strong> and{" "}
							<strong>Edit</strong>. Edit redraws existing covers. Generate creates a scene in the
							style of Tater Picks when artwork is missing.
						</li>
						<li>
							<Link className="tube-link font-semibold" to="/config/tater">
								Link Tater Tube Server to Tater
							</Link>{" "}
							using the pairing PIN. If you’re already paired, skip this step.
						</li>
					</ol>
					<p className="tube-muted text-sm">
						Give the server write access to your media and ROM folders. It saves covers in{" "}
						<strong>Tater Pixel</strong> beside your media or inside each game system’s folder. Your
						originals stay in place.
					</p>
				</div>
				<label className="flex items-center justify-between gap-4">
					<span>
						<strong>Make pixel covers for Retro</strong>
						<span className="tube-muted block">
							Core makes one cover at a time and pauses during playback. Retro shows regular art
							until each cover is ready. Turning this off keeps the files and restores regular art.
						</span>
					</span>
					<input
						className="toggle toggle-primary"
						type="checkbox"
						checked={data.enabled}
						disabled={save.isPending}
						onChange={(e) => save.mutate({ enabled: e.target.checked })}
					/>
				</label>
			</section>
			{error && (
				<p className="alert alert-error" role="alert">
					{error.message}
				</p>
			)}
			{data.enabled && (
				<>
					{data.writeError && (
						<div className="workspace-panel flex flex-col gap-3 sm:flex-row sm:items-center">
							<p role="alert" className="alert alert-error min-w-0 flex-1 [overflow-wrap:anywhere]">
								{data.writeError}
							</p>
							<button
								type="button"
								className="btn btn-sm shrink-0"
								disabled={save.isPending}
								onClick={() => save.mutate({ retry: true })}
							>
								Retry failed covers
							</button>
						</div>
					)}
					{!data.connected ? (
						<p className="alert">
							<span>
								Waiting for Tater Tube Core. If the steps above are complete, check{" "}
								<strong>Tater Tube Core → Settings → Art &amp; voice → Pixel art for Retro</strong>.
								This is on by default.
							</span>
						</p>
					) : (
						!data.edit && (
							<output className="alert alert-warning">
								Enable Edit in Tater → Images to redraw existing covers. While Edit is unavailable,
								only titles without artwork can use Generate.
							</output>
						)
					)}
					<section className="workspace-panel space-y-4">
						<div className="flex flex-wrap items-center justify-between gap-3">
							<div className="min-w-0">
								<h2 className="font-bold">{progress}</h2>
								<output className="tube-muted break-words">{detail}</output>
							</div>
							<button
								type="button"
								disabled={save.isPending || !total}
								className="btn"
								onClick={() => redraw("all", "Regenerate all Retro covers?")}
							>
								<RefreshCw size={16} /> Regenerate all
							</button>
						</div>
						<div className="grid gap-4 md:grid-cols-3">
							{libraries.map(({ kind, label, icon: Icon }) => {
								const counts = data.libraries?.[kind] ?? { total: 0, ready: 0 };
								return (
									<div className="workspace-panel space-y-3" key={kind}>
										<h3 className="flex items-center gap-2 font-semibold">
											<Icon size={18} />
											{label}
										</h3>
										<div>
											{counts.ready.toLocaleString()} / {counts.total.toLocaleString()}
										</div>
										<progress
											className="progress progress-primary w-full"
											aria-label={label}
											value={counts.ready}
											max={counts.total || 1}
										/>
										<button
											type="button"
											className="btn btn-sm w-full"
											disabled={save.isPending || !counts.total}
											onClick={() => redraw(kind, `Regenerate covers for ${label}?`)}
										>
											Regenerate {label}
										</button>
									</div>
								);
							})}
						</div>
						{data.failures > 0 && (
							<p className="tube-muted">
								{data.failures} {data.failures === 1 ? "cover needs" : "covers need"} another
								attempt. Core retries automatically after 15 minutes.
							</p>
						)}
					</section>
				</>
			)}
		</div>
	);
}
