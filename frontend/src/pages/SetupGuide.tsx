import {
	ChevronRight,
	Cpu,
	FolderPlus,
	Gamepad2,
	ListVideo,
	MonitorSmartphone,
	Network,
	Shield,
	SlidersHorizontal,
	Tv,
} from "lucide-react";
import { Link } from "react-router-dom";
import { WorkspaceHeading, WorkspacePanel } from "../components/ui/WorkspacePanel";

const serverSteps = [
	{
		to: "/config/transcoding",
		title: "Check video conversion",
		detail:
			"Use Auto Detect to find an encoder for your server. Save your choice before playing video that needs conversion.",
		icon: Cpu,
	},
	{
		to: "/config/local_media?add=1",
		title: "Add a media library",
		detail:
			"Choose movies, shows, music or a folder. Use a path the server can read, then save and scan.",
		icon: FolderPlus,
	},
	{
		to: "/config/game_library",
		title: "Share games",
		detail: "Choose your ROM folder and review any systems the server couldn’t identify.",
		icon: Gamepad2,
	},
	{
		to: "/config/public_access",
		title: "Share YouTube playlists",
		detail:
			"Choose a playlist from the Playlist Shop or add your own link. Open Public Access on Retro to watch.",
		icon: ListVideo,
	},
	{
		to: "/config/players?pair=1",
		title: "Pair a player",
		detail: "Create a PIN and enter it on your handheld or TV along with the server address.",
		icon: MonitorSmartphone,
	},
	{
		to: "/config/tube_tv",
		title: "Set up Tube TV",
		detail: "Choose your channels and rebuild the guide to use the schedule on all paired players.",
		icon: Tv,
	},
	{
		to: "/config/auth",
		title: "Check dashboard access",
		detail: "Choose who can sign in and manage the server.",
		icon: Shield,
	},
];
const processorSteps = [
	{
		to: "/settings?tab=server",
		title: "Connect to the server",
		detail:
			"Open Settings → Processing nodes on the server to start pairing, then enter the connection details here.",
		icon: Network,
	},
	{
		to: "/libraries?add=1",
		title: "Add a library",
		detail: "Choose paths this processor can read. Enable the jobs you want for each folder.",
		icon: FolderPlus,
	},
	{
		to: "/jobs",
		title: "Choose your jobs",
		detail: "Set up video optimization, breaks and credits, or timeline thumbnails.",
		icon: SlidersHorizontal,
	},
	{
		to: "/settings?tab=access",
		title: "Check dashboard access",
		detail: "Choose who can manage this processor.",
		icon: Shield,
	},
];
export function SetupGuide({ processor }: { processor: boolean }) {
	return (
		<div className="space-y-5">
			<WorkspaceHeading
				title="Setup guide"
				description="Choose a step to open its settings. You can return here at any time."
			/>
			<WorkspacePanel
				title={processor ? "Set up your processor" : "Set up your server"}
				action={<img src="/pwa-192x192.png" alt="" width={52} height={52} />}
			>
				{(processor ? processorSteps : serverSteps).map(({ to, title, detail, icon: Icon }) => (
					<Link className="tube-item" key={to} to={to}>
						<span className="tube-symbol">
							<Icon />
						</span>
						<span className="flex-1">
							<strong>{title}</strong>
							<small>{detail}</small>
						</span>
						<ChevronRight size={16} />
					</Link>
				))}
			</WorkspacePanel>
		</div>
	);
}
