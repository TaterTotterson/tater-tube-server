import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
	ArrowDown,
	ArrowUp,
	Check,
	ExternalLink,
	ListVideo,
	Pencil,
	Plus,
	Store,
	Trash2,
} from "lucide-react";
import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { apiClient } from "../../api/client";
import { useConfirm } from "../../contexts/ModalContext";
import type { PublicPlaylist } from "../../types/publicAccess";
import { ConfigMiniTabs } from "./ConfigMiniTabs";

// The original Retro collection. Only playlists the user adds go to players.
const playlistShop = [
	{
		id: "PLejgWcMCJnnOxUaRCicf7-m3tz7flNgBU",
		title: "Public Access Starter",
		description: "Retro’s original mix of music videos from the ’80s, ’90s and 2000s.",
	},
];

const key = ["public-access"];
const youtubeLink = (id: string) => `https://www.youtube.com/playlist?list=${id}`;

export function PublicAccess() {
	const client = useQueryClient();
	const { confirmAction } = useConfirm();
	const query = useQuery({
		queryKey: key,
		queryFn: () => apiClient.publicAccess(),
		refetchOnWindowFocus: false,
	});
	const [tab, setTab] = useState<"library" | "shop">("library");
	const [editing, setEditing] = useState<string>();
	const [title, setTitle] = useState("");
	const [link, setLink] = useState("");
	const input = useRef<HTMLInputElement>(null);
	function reset() {
		setTitle("");
		setLink("");
		setEditing(undefined);
	}
	const save = useMutation({
		mutationFn: (change: { revision: number; playlists: PublicPlaylist[]; form?: boolean }) =>
			apiClient.publicAccess({ revision: change.revision, playlists: change.playlists }),
		onSuccess: (next, change) => {
			client.setQueryData(key, next);
			if (change.form) reset();
		},
	});
	const data = query.data;
	if (!data) return <output>{query.error?.message || "Loading playlists…"}</output>;
	const { revision, playlists } = data;
	function move(index: number, offset: number) {
		const next = playlists.slice();
		next.splice(index + offset, 0, ...next.splice(index, 1));
		save.mutate({ revision, playlists: next });
	}
	const error = save.error || query.error;
	const savedIds = new Set(playlists.map((playlist) => playlist.id));
	return (
		<div className="space-y-4">
			<div className="flex flex-wrap items-center justify-between gap-3">
				<p className="tube-muted">
					Open Public Access on Retro to browse these playlists or start TV Mode.
				</p>
				<Link className="btn" to="/config/players?pair=1">
					Pair player
				</Link>
			</div>
			{(!data.resolver || !data.runtime) && (
				<div role="alert" className="alert alert-warning">
					Install{" "}
					{[!data.resolver && "yt-dlp", !data.runtime && "Deno"].filter(Boolean).join(" and ")} on
					the server and restart it for YouTube playback. You can still save playlists.
				</div>
			)}
			<ConfigMiniTabs
				label="YouTube sections"
				tabs={[
					{
						id: "library",
						label: "My playlists",
						icon: <ListVideo size={16} />,
						count: playlists.length,
					},
					{ id: "shop", label: "Playlist Shop", icon: <Store size={16} /> },
				]}
				activeTab={tab}
				onChange={setTab}
			/>
			<fieldset disabled={save.isPending || query.isFetching} className="min-w-0 space-y-4">
				{error && (
					<div className="alert alert-error" role="alert">
						{error.message}
						<button
							className="btn btn-sm"
							type="button"
							onClick={() => {
								reset();
								save.reset();
								void query.refetch();
							}}
						>
							Reload
						</button>
					</div>
				)}
				{tab === "shop" ? (
					<section className="workspace-panel space-y-3">
						<h2 className="font-semibold">Playlist Shop</h2>
						<p className="tube-muted">Add a playlist to share it with every paired Retro player.</p>
						{playlistShop.map(({ id, title, description }) => {
							const added = savedIds.has(id);
							return (
								<article
									key={id}
									className="flex flex-wrap items-center gap-4 border-base-content/10 border-t pt-4"
								>
									<div className="min-w-0 flex-1 basis-64 space-y-1">
										<h3 className="font-semibold">{title}</h3>
										<p className="tube-muted">{description}</p>
										<a
											className="tube-muted inline-flex items-center gap-1"
											href={youtubeLink(id)}
											target="_blank"
											rel="noreferrer"
										>
											Preview on YouTube <ExternalLink size={12} />
										</a>
									</div>
									{added ? (
										<span className="inline-flex items-center gap-2 font-medium text-sm">
											<Check size={16} /> In my playlists
										</span>
									) : (
										<button
											type="button"
											className="btn btn-primary"
											onClick={() =>
												save.mutate({ revision, playlists: [...playlists, { id, title }] })
											}
										>
											<Plus size={16} /> Add to playlists
										</button>
									)}
								</article>
							);
						})}
						<output className="tube-muted block">
							{save.isPending
								? "Saving…"
								: save.isSuccess
									? "Saved. Reopen Public Access on Retro to see changes."
									: ""}
						</output>
					</section>
				) : (
					<>
						<form
							className="workspace-panel space-y-3"
							onSubmit={(event) => {
								event.preventDefault();
								const item = { id: link.trim(), title: title.trim() };
								const next = editing
									? playlists.map((p) => (p.id === editing ? item : p))
									: [...playlists, item];
								save.mutate({ revision, playlists: next, form: true });
							}}
						>
							<h2 className="font-semibold">{editing ? "Edit playlist" : "Add a playlist"}</h2>
							<div className="grid items-end gap-3 md:grid-cols-[2fr_1fr_auto]">
								<label className="grid min-w-0 gap-1 text-sm">
									YouTube playlist link or ID
									<input
										required
										ref={input}
										className="input w-full"
										value={link}
										maxLength={4096}
										placeholder="Paste a YouTube playlist link"
										onChange={(e) => setLink(e.target.value)}
									/>
								</label>
								<label className="grid min-w-0 gap-1 text-sm">
									Name on Retro
									<input
										required
										className="input w-full"
										value={title}
										maxLength={100}
										placeholder="Saturday cartoons"
										onChange={(e) => setTitle(e.target.value)}
									/>
								</label>
								<div className="flex gap-2">
									{editing && (
										<button
											className="btn"
											type="button"
											onClick={() => {
												reset();
												save.reset();
											}}
										>
											Cancel
										</button>
									)}
									<button
										className="btn btn-primary"
										type="submit"
										disabled={!link.trim() || !title.trim()}
									>
										{!editing && <Plus size={16} />}
										{editing ? "Save changes" : "Add playlist"}
									</button>
								</div>
							</div>
							<p className="tube-muted">
								Use a public or unlisted playlist that plays without signing in. Each playlist
								becomes a channel when Auto Channels is on.
							</p>
						</form>
						<section className="workspace-panel">
							<div className="flex flex-wrap items-center justify-between gap-2 pb-3">
								<h2 className="flex items-center gap-2 font-semibold">
									<ListVideo size={18} /> Playlists ({playlists.length})
								</h2>
								<output className="tube-muted">
									{save.isPending
										? "Saving…"
										: save.isSuccess
											? "Saved. Reopen Public Access on Retro to see changes."
											: "In browsing order"}
								</output>
							</div>
							{!playlists.length && (
								<p className="tube-muted">
									Paste a link above or choose a playlist from the{" "}
									<button type="button" className="underline" onClick={() => setTab("shop")}>
										Playlist Shop
									</button>
									.
								</p>
							)}
							{playlists.map((p, i) => (
								<div
									className="flex flex-wrap items-center gap-3 border-base-content/10 border-t py-3"
									key={p.id}
								>
									<span className="tube-kicker">{String(i + 1).padStart(2, "0")}</span>
									<div className="min-w-0 flex-1 basis-44">
										<div className="truncate font-semibold" title={p.title}>
											{p.title}
										</div>
										<a
											className="tube-muted inline-flex items-center gap-1"
											href={youtubeLink(p.id)}
											target="_blank"
											rel="noreferrer"
										>
											Open on YouTube <ExternalLink size={12} />
										</a>
									</div>
									<fieldset className="flex gap-1" disabled={!!editing}>
										<button
											className="btn btn-sm"
											type="button"
											aria-label={`Move ${p.title} up`}
											disabled={i === 0}
											onClick={() => move(i, -1)}
										>
											<ArrowUp size={15} />
										</button>
										<button
											className="btn btn-sm"
											type="button"
											aria-label={`Move ${p.title} down`}
											disabled={i === playlists.length - 1}
											onClick={() => move(i, 1)}
										>
											<ArrowDown size={15} />
										</button>
										<button
											className="btn btn-sm"
											type="button"
											aria-label={`Edit ${p.title}`}
											onClick={() => {
												save.reset();
												setTitle(p.title);
												setLink(youtubeLink(p.id));
												setEditing(p.id);
												input.current?.focus();
											}}
										>
											<Pencil size={15} /> Edit
										</button>
										<button
											className="btn btn-sm"
											type="button"
											aria-label={`Remove ${p.title}`}
											onClick={async () => {
												if (
													await confirmAction(
														`Remove ${p.title}?`,
														"This removes the playlist from all paired Retro players. The original stays on YouTube.",
														{ type: "warning", confirmText: "Remove" },
													)
												)
													save.mutate({
														revision,
														playlists: playlists.filter((item) => item.id !== p.id),
													});
											}}
										>
											<Trash2 size={15} />
										</button>
									</fieldset>
								</div>
							))}
						</section>
					</>
				)}
			</fieldset>
		</div>
	);
}
