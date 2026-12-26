import {
	Activity,
	AlertTriangle,
	ArrowLeft,
	Archive,
	Cog,
	Cpu,
	Download,
	Film,
	Folder,
	Gamepad2,
	ListVideo,
	HardDrive,
	Link as LinkIcon,
	Network,
	Radio,
	RefreshCw,
	ScanSearch,
	Server,
	Shield,
	Sparkles,
	Sun,
	Tv,
	Wrench,
	Users,
	ChevronRight,
	type LucideIcon,
} from "lucide-react";
import { useState } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { WorkspaceHeading, WorkspacePanel } from "../components/ui/WorkspacePanel";
import { TubeTabs } from "../components/config/TubeTabs";
import { ArrsConfigSection } from "../components/config/ArrsConfigSection";
import { AuthConfigSection } from "../components/config/AuthConfigSection";
import { ComingSoonSection } from "../components/config/ComingSoonSection";
import { HDREnhancementConfigSection } from "../components/config/HDREnhancementConfigSection";
import { HealthConfigSection } from "../components/config/HealthConfigSection";
import { LibraryOptimizerConfigSection } from "../components/config/LibraryOptimizerConfigSection";
import { PublicAccess } from "../components/config/PublicAccess";
import { GameLibrary } from "../components/config/GameLibrary";
import { TaterPak } from "../components/config/TaterPak";
import { LocalMediaConfigSection } from "../components/config/LocalMediaConfigSection";
import { MediaMarkersConfigSection } from "../components/config/MediaMarkersConfigSection";
import { MetadataConfigSection } from "../components/config/MetadataConfigSection";
import { NewznabConfigSection } from "../components/config/NewznabConfigSection";
import { OverTheAirConfigSection } from "../components/config/OverTheAirConfigSection";
import { ProvidersConfigSection } from "../components/config/ProvidersConfigSection";
import { SABnzbdConfigSection } from "../components/config/SABnzbdConfigSection";
import { SeekPreviewsConfigSection } from "../components/config/SeekPreviewsConfigSection";
import { StreamingConfigSection } from "../components/config/StreamingConfigSection";
import { SystemConfigSection } from "../components/config/SystemConfigSection";
import { TaterBumpersConfigSection } from "../components/config/TaterBumpersConfigSection";
import { TaterConfigSection } from "../components/config/TaterConfigSection";
import { TaterPlayersConfigSection } from "../components/config/TaterPlayersConfigSection";
import { TranscodingConfigSection } from "../components/config/TranscodingConfigSection";
import { TubeTVConfigSection } from "../components/config/TubeTVConfigSection";
import { UpscalingConfigSection } from "../components/config/UpscalingConfigSection";
import { ImportConfigSection } from "../components/config/WorkersConfigSection";
import { ProcessingNodes } from "../components/processing/ProcessingNodes";
import { ErrorAlert } from "../components/ui/ErrorAlert";
import { LoadingSpinner } from "../components/ui/LoadingSpinner";
import { RestartRequiredBanner } from "../components/ui/RestartRequiredBanner";
import { useConfirm } from "../contexts/ModalContext";
import { useAuth } from "../hooks/useAuth";
import {
	useConfig,
	useReloadConfig,
	useRestartServer,
	useUpdateConfigSection,
} from "../hooks/useConfig";
import type {
	ArrsConfig,
	AuthConfig,
	ConfigSection,
	ConfigResponse,
	HDREnhancementConfig,
	HealthConfig,
	ImportConfig,
	LibraryOptimizerConfig,
	LocalMediaConfig,
	LogFormData,
	MediaMarkersConfig,
	MetadataConfig,
	NewznabConfig,
	OverTheAirConfig,
	ProviderConfig,
	SABnzbdConfig,
	SeekPreviewsConfig,
	SegmentCacheConfig,
	StreamingConfig,
	TaterBumpersConfig,
	TranscodingConfig,
	TubeTVConfig,
	UpscalingConfig,
} from "../types/config";
import { CONFIG_SECTIONS } from "../types/config";

type Page = { name: ConfigSection | "system"; label: string; hint: string; icon: LucideIcon };
const mainPages: Page[] = [
	{
		name: "players",
		label: "Players",
		hint: "Pair a device or manage its companion display.",
		icon: Users,
	},
	{
		name: "tube_tv",
		label: "Tube TV",
		hint: "Choose what plays on your channels and when.",
		icon: Tv,
	},
	{
		name: "tater_bumpers",
		label: "Tube TV",
		hint: "Choose where players show Tater Tube bumpers.",
		icon: Film,
	},
	{
		name: "over_the_air",
		label: "Over The Air",
		hint: "Share your HDHomeRun with paired Retro players.",
		icon: Radio,
	},
	{
		name: "local_media",
		label: "Media libraries",
		hint: "Choose the folders players can browse in The Tube and Tape Deck.",
		icon: Folder,
	},
	{
		name: "game_library",
		label: "Game library",
		hint: "Share ROMs with Game Center and match each folder to a system.",
		icon: Gamepad2,
	},
	{
		name: "public_access",
		label: "YouTube",
		hint: "Share YouTube playlists with all paired Retro players.",
		icon: ListVideo,
	},
];
const groups: Record<string, Page[]> = {
	Playback: [
		{
			name: "transcoding",
			label: "Video conversion",
			hint: "Hardware transcoding, quality and compatibility",
			icon: Cpu,
		},
		{
			name: "streaming",
			label: "Streaming",
			hint: "Buffering, prefetch and disk cache",
			icon: Download,
		},
		{
			name: "upscaling",
			label: "Upscaling",
			hint: "Improve lower-resolution video",
			icon: Sparkles,
		},
		{
			name: "hdr_enhancement",
			label: "HDR enhancement",
			hint: "Adjust brightness, color and contrast",
			icon: Sun,
		},
	],
	"Background jobs": [
		{
			name: "library_optimizer",
			label: "Library optimization",
			hint: "Prepare files for smoother playback",
			icon: Wrench,
		},
		{
			name: "media_markers",
			label: "Breaks & credits",
			hint: "Detect intros, breaks and credits",
			icon: Film,
		},
		{
			name: "seek_previews",
			label: "Seek previews",
			hint: "Generate thumbnails for the timeline",
			icon: ScanSearch,
		},
		{
			name: "taterpak",
			label: "TaterPak",
			hint: "Pack ROMs, manage backups and restore packed games",
			icon: Archive,
		},
		{
			name: "import",
			label: "NZB processing",
			hint: "Control how many releases are prepared at once",
			icon: Activity,
		},
	],
	Connections: [
		{
			name: "tater",
			label: "Tater",
			hint: "Connect Tater Core and manage recommendations",
			icon: LinkIcon,
		},
		{
			name: "processing_nodes",
			label: "Processing nodes",
			hint: "Pair and monitor other computers",
			icon: Network,
		},
		{
			name: "arrs",
			label: "Media managers",
			hint: "Connect Sonarr and Radarr for replacements",
			icon: Server,
		},
		{
			name: "providers",
			label: "Usenet providers",
			hint: "Add and test NNTP connections",
			icon: HardDrive,
		},
		{
			name: "newznab",
			label: "Stream catalog",
			hint: "Choose what Newznab shows on players",
			icon: Radio,
		},
	],
	Administration: [
		{
			name: "auth",
			label: "Dashboard access",
			hint: "Set or change the dashboard password",
			icon: Shield,
		},
		{ name: "system", label: "Server & logs", hint: "Logging, diagnostics and API key", icon: Cog },
		{
			name: "metadata",
			label: "Stream metadata",
			hint: "Choose where NZB data and cache state are stored",
			icon: Folder,
		},
	],
};
function SettingsDirectory({ config }: { config: ConfigResponse }) {
	const status: Partial<Record<Page["name"], boolean>> = {
		hdr_enhancement: config.hdr_enhancement?.enabled ?? undefined,
		upscaling: config.upscaling?.mode ? config.upscaling.mode !== "off" : undefined,
		library_optimizer: config.library_optimizer?.enabled,
		media_markers: config.media_markers?.enabled,
		seek_previews: config.seek_previews?.enabled,
		newznab: config.newznab?.enabled,
		auth: config.auth?.login_required,
	};
	return (
		<div className="grid items-start gap-4 md:grid-cols-2">
			{Object.entries(groups).map(([title, pages]) => (
				<WorkspacePanel title={title} key={title} className="tube-directory">
					{pages.map(({ name, label, hint, icon: Icon }) => (
						<Link className="tube-item" to={`/config/${name}`} key={name}>
							<span
								className={`tube-symbol ${title === "Connections" ? "blue" : title === "Background jobs" ? "purple" : ""}`}
							>
								<Icon />
							</span>
							<span className="flex-1">
								<strong>{label}</strong>
								<small>{hint}</small>
							</span>
							{status[name] !== undefined && (
								<span className={`tube-state ${status[name] ? "positive" : ""}`}>
									{status[name] ? "On" : "Off"}
								</span>
							)}
							<ChevronRight size={16} />
						</Link>
					))}
				</WorkspacePanel>
			))}
		</div>
	);
}

export function ConfigurationPage() {
	const { data: config, isLoading, error, refetch } = useConfig();
	const reloadConfig = useReloadConfig();
	const restartServer = useRestartServer();
	const updateConfigSection = useUpdateConfigSection();
	const { recheckAuth } = useAuth();
	const { confirmAction } = useConfirm();

	const { section } = useParams<{ section: string }>();

	const main = mainPages.find((page) => page.name === section);
	const page =
		main ??
		Object.values(groups)
			.flat()
			.find((page) => page.name === section);
	const activeSection = page?.name;

	const [restartRequiredConfigs, setRestartRequiredConfigs] = useState<string[]>([]);
	const [isRestartBannerDismissed, setIsRestartBannerDismissed] = useState(() => {
		// Initialize from session storage on component mount
		return sessionStorage.getItem("restartBannerDismissed") === "true";
	});

	// Helper functions for restart required state
	const addRestartRequiredConfig = (configName: string) => {
		setRestartRequiredConfigs((prev) => (prev.includes(configName) ? prev : [...prev, configName]));
		setIsRestartBannerDismissed(false);
	};

	const handleDismissRestartBanner = () => {
		setIsRestartBannerDismissed(true);
		sessionStorage.setItem("restartBannerDismissed", "true");
	};

	// Clear restart state on config reload (indicates server restart)
	const handleReloadConfig = async () => {
		try {
			await reloadConfig.mutateAsync();
			setRestartRequiredConfigs([]);
			setIsRestartBannerDismissed(false);
			sessionStorage.removeItem("restartBannerDismissed");
		} catch (error) {
			console.error("Failed to reload configuration:", error);
		}
	};

	// Handle server restart
	const handleRestartServer = async () => {
		const confirmed = await confirmAction(
			"Restart Server",
			"This will restart the entire server. All active connections will be lost. Continue?",
			{
				type: "error",
				confirmText: "Restart Server",
				confirmButtonClass: "btn-error",
			},
		);
		if (!confirmed) {
			return;
		}

		try {
			await restartServer.mutateAsync(false);
			// Clear local state since server is restarting
			setRestartRequiredConfigs([]);
			setIsRestartBannerDismissed(false);
			sessionStorage.removeItem("restartBannerDismissed");

			// Wait a bit for the server to restart, then reload the page
			setTimeout(() => {
				window.location.reload();
			}, 3000);
		} catch (error) {
			console.error("Failed to restart server:", error);
		}
	};

	// Handle configuration updates
	// biome-ignore lint/suspicious/noExplicitAny: accepts various config types
	const handleConfigUpdate = async (section: string, data: any) => {
		try {
			if (section === "auth") {
				await updateConfigSection.mutateAsync({
					section: "auth",
					config: { auth: data as unknown as AuthConfig },
				});
				// Re-evaluate auth state so loginRequired reflects the new config immediately
				await recheckAuth();
			} else if (section === "streaming") {
				await updateConfigSection.mutateAsync({
					section: "streaming",
					config: { streaming: data as unknown as StreamingConfig },
				});
			} else if (section === "transcoding") {
				await updateConfigSection.mutateAsync({
					section: "transcoding",
					config: { transcoding: data as unknown as TranscodingConfig },
				});
			} else if (section === "upscaling") {
				await updateConfigSection.mutateAsync({
					section: "upscaling",
					config: { upscaling: data as unknown as UpscalingConfig },
				});
			} else if (section === "hdr_enhancement") {
				await updateConfigSection.mutateAsync({
					section: "hdr_enhancement",
					config: { hdr_enhancement: data as unknown as HDREnhancementConfig },
				});
			} else if (section === "library_optimizer") {
				await updateConfigSection.mutateAsync({
					section: "library_optimizer",
					config: { library_optimizer: data as unknown as LibraryOptimizerConfig },
				});
			} else if (section === "media_markers") {
				await updateConfigSection.mutateAsync({
					section: "media_markers",
					config: { media_markers: data as unknown as MediaMarkersConfig },
				});
			} else if (section === "seek_previews") {
				await updateConfigSection.mutateAsync({
					section: "seek_previews",
					config: { seek_previews: data as unknown as SeekPreviewsConfig },
				});
			} else if (section === "segment_cache") {
				await updateConfigSection.mutateAsync({
					section: "segment_cache",
					config: { segment_cache: data as unknown as SegmentCacheConfig },
				});
			} else if (section === "import") {
				await updateConfigSection.mutateAsync({
					section: "import",
					config: { import: data as unknown as ImportConfig },
				});
			} else if (section === "metadata" && config) {
				const metadataData = data as unknown as MetadataConfig;
				const rootPathChanged = metadataData.root_path !== config.metadata.root_path;
				await updateConfigSection.mutateAsync({
					section: "metadata",
					config: { metadata: metadataData },
				});
				if (rootPathChanged) addRestartRequiredConfig("Metadata Root Path");
			} else if (section === "sabnzbd") {
				await updateConfigSection.mutateAsync({
					section: "sabnzbd",
					config: { sabnzbd: data as unknown as SABnzbdConfig },
				});
			} else if (section === "arrs") {
				await updateConfigSection.mutateAsync({
					section: "arrs",
					config: { arrs: data as unknown as ArrsConfig },
				});
			} else if (section === "health") {
				await updateConfigSection.mutateAsync({
					section: "health",
					config: { health: data as unknown as HealthConfig },
				});
			} else if (section === "newznab") {
				await updateConfigSection.mutateAsync({
					section: "newznab",
					config: { newznab: data as unknown as NewznabConfig },
				});
			} else if (section === "local_media") {
				await updateConfigSection.mutateAsync({
					section: "local_media",
					config: { local_media: data as unknown as LocalMediaConfig },
				});
			} else if (section === "tube_tv") {
				await updateConfigSection.mutateAsync({
					section: "tube_tv",
					config: { tube_tv: data as unknown as TubeTVConfig },
				});
			} else if (section === "over_the_air") {
				await updateConfigSection.mutateAsync({
					section: "over_the_air",
					config: { over_the_air: data as OverTheAirConfig },
				});
			} else if (section === "tater_bumpers") {
				await updateConfigSection.mutateAsync({
					section: "tater_bumpers",
					config: { tater_bumpers: data as unknown as TaterBumpersConfig },
				});
			} else if (section === "providers") {
				await updateConfigSection.mutateAsync({
					section: "providers",
					config: { providers: data as unknown as ProviderConfig[] },
				});
			} else if (section === "log") {
				const logData = data as unknown as LogFormData & { profiler_enabled?: boolean };
				const { profiler_enabled, ...logConfig } = logData;
				await updateConfigSection.mutateAsync({
					section: "system",
					config: {
						log: logConfig,
						profiler_enabled: profiler_enabled,
					},
				});
			}
		} catch (error) {
			console.error("Failed to update configuration:", error);
			throw error;
		}
	};

	if (isLoading) {
		return (
			<div className="flex h-[60vh] w-full items-center justify-center">
				<LoadingSpinner size="lg" />
			</div>
		);
	}

	if (error) {
		return (
			<div className="space-y-4">
				<h1 className="workspace-title">Settings</h1>
				<ErrorAlert error={error as Error} onRetry={() => refetch()} />
			</div>
		);
	}

	if (!config) {
		return (
			<div className="space-y-4">
				<h1 className="workspace-title">Settings</h1>
				<div className="alert alert-warning">
					<AlertTriangle className="h-6 w-6" />
					<div>
						<div className="font-bold">Configuration Not Available</div>
						<div className="text-sm">Unable to load configuration.</div>
					</div>
				</div>
			</div>
		);
	}

	if (section && !page) return <Navigate to="/config" replace />;

	return (
		<div className="space-y-5">
			{page && !main && (
				<Link className="tube-link" to="/config">
					<ArrowLeft size={14} /> All settings
				</Link>
			)}
			<WorkspaceHeading title={page?.label ?? "Settings"} description={page?.hint}>
				{(!page || activeSection === "system") && (
					<div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
						<button
							type="button"
							className="btn btn-ghost btn-sm border-base-300 bg-base-100 hover:bg-base-200"
							onClick={handleReloadConfig}
							disabled={reloadConfig.isPending}
						>
							{reloadConfig.isPending ? (
								<LoadingSpinner size="sm" />
							) : (
								<RefreshCw className="h-4 w-4" />
							)}
							Reload
						</button>

						<button
							type="button"
							className="btn btn-error btn-outline btn-sm"
							onClick={handleRestartServer}
							disabled={restartServer.isPending}
						>
							{restartServer.isPending ? (
								<LoadingSpinner size="sm" />
							) : (
								<Radio className="h-4 w-4" />
							)}
							Restart
						</button>
					</div>
				)}
			</WorkspaceHeading>
			<RestartRequiredBanner
				restartRequiredConfigs={restartRequiredConfigs}
				onDismiss={handleDismissRestartBanner}
				isDismissed={isRestartBannerDismissed}
			/>

			{activeSection === "tater_bumpers" && <TubeTabs />}
			{!activeSection ? (
				<SettingsDirectory config={config} />
			) : (
				<div key={activeSection} className="tube-settings min-w-0">
					{activeSection === "auth" && (
						<AuthConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "import" && (
						<ImportConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "metadata" && (
						<MetadataConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "streaming" && (
						<StreamingConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "transcoding" && (
						<TranscodingConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "upscaling" && (
						<UpscalingConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "hdr_enhancement" && (
						<HDREnhancementConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "library_optimizer" && (
						<LibraryOptimizerConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "media_markers" && (
						<MediaMarkersConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "system" && (
						<SystemConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							onRefresh={async () => {
								await refetch();
							}}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "seek_previews" && (
						<SeekPreviewsConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "providers" && (
						<ProvidersConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "sabnzbd" && (
						<SABnzbdConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "arrs" && (
						<ArrsConfigSection
							cleanupOnly
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "health" && (
						<HealthConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "newznab" && (
						<NewznabConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "game_library" && <GameLibrary />}
					{activeSection === "taterpak" && <TaterPak />}
					{activeSection === "public_access" && <PublicAccess />}
					{activeSection === "local_media" && (
						<LocalMediaConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "tube_tv" && (
						<TubeTVConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "over_the_air" && (
						<OverTheAirConfigSection
							address={config.over_the_air?.hdhomerun_address ?? ""}
							onSave={(address) => handleConfigUpdate("over_the_air", { hdhomerun_address: address })}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "tater_bumpers" && (
						<TaterBumpersConfigSection
							config={config}
							onUpdate={handleConfigUpdate}
							isUpdating={updateConfigSection.isPending}
						/>
					)}
					{activeSection === "players" && (
						<TaterPlayersConfigSection
							config={config}
							onRefresh={async () => {
								await refetch();
							}}
						/>
					)}
					{activeSection === "processing_nodes" && <ProcessingNodes configure />}
					{activeSection === "tater" && <TaterConfigSection />}
					{![
						"auth",
						"import",
						"metadata",
						"streaming",
						"transcoding",
						"upscaling",
						"hdr_enhancement",
						"library_optimizer",
						"media_markers",
						"seek_previews",
						"system",
						"providers",
						"sabnzbd",
						"arrs",
						"processing_nodes",
						"health",
						"newznab",
						"local_media",
						"game_library",
						"taterpak",
						"public_access",
						"tube_tv",
						"over_the_air",
						"tater_bumpers",
						"players",
						"tater",
					].includes(activeSection) && (
						<ComingSoonSection
							sectionName={CONFIG_SECTIONS[activeSection]?.title || activeSection}
						/>
					)}
				</div>
			)}
		</div>
	);
}
