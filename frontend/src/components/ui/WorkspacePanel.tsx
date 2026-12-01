import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { APIError } from "../../api/client";

export function WorkspaceHeading({
	title,
	description,
	children,
}: {
	title: string;
	description?: string;
	children?: ReactNode;
}) {
	return (
		<div className="flex flex-wrap items-end justify-between gap-4">
			<div className="min-w-0">
				<h1 className="workspace-title">{title}</h1>
				{description && <p className="mt-1.5 text-sm text-base-content/65">{description}</p>}
			</div>
			{children}
		</div>
	);
}

export function WorkspacePanel({
	title,
	icon: Icon,
	action,
	children,
	className = "",
}: {
	title: string;
	icon?: LucideIcon;
	action?: ReactNode;
	children: ReactNode;
	className?: string;
}) {
	return (
		<section className={`workspace-panel min-w-0 ${className}`}>
			<div className="mb-4 flex flex-wrap items-center justify-between gap-2">
				<h2 className="flex min-w-0 items-center gap-2 text-base font-semibold">
					{Icon && <Icon className="h-[18px] w-[18px] shrink-0 text-primary" aria-hidden="true" />}
					{title}
				</h2>
				{action}
			</div>
			{children}
		</section>
	);
}

export function WorkspaceMetric({
	label,
	value,
	icon: Icon,
	detail,
	featured,
}: {
	label: string;
	value: string;
	icon: LucideIcon;
	detail?: string;
	featured?: boolean;
}) {
	return (
		<div className={`workspace-panel workspace-metric ${featured ? "workspace-featured" : ""}`}>
			<div className="flex items-center justify-between gap-2 text-sm font-medium text-base-content/70">
				{label}
				<Icon className="h-[18px] w-[18px] shrink-0 text-primary" aria-hidden="true" />
			</div>
			<div className="mt-2 text-3xl font-bold tracking-tight tabular-nums">{value}</div>
			{detail && <div className="mt-1 text-xs text-base-content/65">{detail}</div>}
		</div>
	);
}

export function workError(error: unknown) {
	if (error instanceof APIError) return [error.message, error.details].filter(Boolean).join(". ");
	return error instanceof Error ? error.message : "The request could not be completed.";
}

export function workspaceBytes(bytes = 0) {
	if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
	const units = ["B", "KB", "MB", "GB", "TB", "PB"];
	const exponent = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
	return `${Number((bytes / 1024 ** exponent).toFixed(exponent === 0 ? 0 : 1))} ${units[exponent]}`;
}

export function workspaceDate(value?: string) {
	if (!value) return "Never";
	const date = new Date(value);
	return Number.isFinite(date.getTime()) && date.getFullYear() > 1
		? date.toLocaleString()
		: "Never";
}
