export interface Workspace {
	role: "server" | "processor";
	version: string;
}

export interface ProcessorJob {
	name: string;
	state: string;
	file?: string;
	message?: string;
	running: boolean;
	completed: number;
	queued: number;
	failed: number;
	processed: number;
	total: number;
}

export interface ProcessorReport {
	version: string;
	files: number;
	library_bytes: number;
	codecs?: Record<string, number>;
	jobs: ProcessorJob[];
	savings: {
		completed_files: number;
		library_bytes: number;
		codecs?: Record<string, number>;
		original_bytes: number;
		output_bytes: number;
		saved_bytes: number;
	};
}

export interface ProcessingNode extends Partial<ProcessorReport> {
	id: string;
	name: string;
	online: boolean;
	last_seen: string;
}

export interface ProcessorLink {
	url: string;
	has_token: boolean;
	pause_during_playback: boolean;
	last_contact: string;
	status: string;
	playback_active: boolean;
}

export type CleanupAction = "dismiss" | "quarantine" | "delete" | "replace";
export interface CleanupFinding {
	review_only?: boolean;
	id: string;
	path: string;
	category_id: string;
	library_type: string;
	task: string;
	evidence: string;
	size: number;
	detected_at: string;
	status: string;
	quarantine_path?: string;
	manager?: string;
}

export interface CleanupResults {
	records: CleanupFinding[];
	review: number;
	total: number;
	has_managers: boolean;
}

export interface ProcessorPolicy {
	paused: boolean;
	marker_jobs: number;
}
