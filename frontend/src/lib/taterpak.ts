import type { GameSettings, TaterPakSettings } from "../types/config";

export function scanIntervals(settings: GameSettings) {
	return { hours: settings.fullScanHours || 6, minutes: settings.changeCheckMinutes || 5 };
}

export function packingMode(settings: TaterPakSettings) {
	switch (settings.mode) {
		case "64":
			return "Maximum · 64 inputs";
		case "fast":
			return "Fast load";
		default:
			return "Standard · 32 inputs";
	}
}
