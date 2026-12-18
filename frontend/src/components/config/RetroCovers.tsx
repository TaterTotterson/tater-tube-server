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
				<label className="flex items-center justify-between gap-4">
					<span>
						<strong>Make pixel covers for Retro</strong>
						<span className="tube-muted block">
							Work through the library one cover at a time. Pause during playback and pick up new
							titles after scans.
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
				<p>
					With <strong>Edit</strong> enabled in Tater → Images, Core redraws your existing artwork,
					including TMDB posters and Libretro box art. When there’s no image,{" "}
					<strong>Generate</strong> creates a scene from the title and library details in the style
					of Tater Picks.
				</p>
				<p className="tube-muted">
					Retro uses regular artwork until a pixel cover is ready. Other players always keep the
					original. Retro copies go in a separate <strong>Tater Pixel</strong> folder beside the
					media or inside each game system. Read-only libraries use server storage. Turning this off
					keeps your copies.
				</p>
			</section>
			{error && (
				<p className="alert alert-error" role="alert">
					{error.message}
				</p>
			)}
			{data.enabled && (
				<>
					{!data.connected ? (
						<p className="alert">
							<span>
								<Link className="tube-link" to="/config/tater">
									Pair an updated Tater Tube Core
								</Link>
								, turn on Pixel art for Retro in Core, then enable Generate and Edit in Tater →
								Images.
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
								{data.failures} could not be processed. Tater will retry automatically after 15
								minutes.
							</p>
						)}
					</section>
				</>
			)}
		</div>
	);
}
