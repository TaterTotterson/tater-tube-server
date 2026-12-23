import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { apiClient } from "../api/client";
import type { GameSettings } from "../types/config";
import { useGameLibrary } from "./useWorkspace";

// Game library and TaterPak share a server-side save followed by an asynchronous scan.
export function useGameSettings(
	draft: object | undefined,
	onSaved: () => void,
	watchCovers = false,
) {
	const submitted = useRef<object | undefined>(undefined);
	const client = useQueryClient();
	const { data, error } = useGameLibrary(true, watchCovers);
	const save = useMutation({
		mutationFn: (settings: GameSettings) => apiClient.gameLibrary(settings),
		onSuccess: async (next) => {
			await client.cancelQueries({ queryKey: ["game-library"], exact: true });
			client.setQueryData(["game-library"], next);
		},
	});
	useEffect(() => {
		if (save.isSuccess && data && !data.saving) {
			save.reset();
			// Editing stays enabled during a save. Only clear the submitted draft.
			if (!data.failure && submitted.current === draft) onSaved();
		}
	}, [save.isSuccess, data, save.reset, draft, onSaved]);

	const submit = (next: GameSettings) => {
		if (!data) return;
		submitted.current = draft;
		save.mutate(next);
	};
	const saving = save.isPending || !!data?.saving;
	const scanStatus = saving
		? "Applying settings and scanning. You can keep editing."
		: data?.checking
			? "Checking ROM folders for changes in the background."
			: data?.running
				? data.packingRevision
					? "Scanning in the background. Showing the last completed scan."
					: "Scanning the library. Games will appear when the scan finishes."
				: "";
	return {
		data,
		submit,
		saving,
		scanStatus,
		failure: save.error?.message || error?.message || data?.failure,
	};
}
