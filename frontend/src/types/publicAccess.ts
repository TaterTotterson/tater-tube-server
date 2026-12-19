export type PublicPlaylist = { id: string; title: string };
export type PublicLibrary = {
	revision: number;
	playlists: PublicPlaylist[];
	resolver: boolean;
	runtime: boolean;
};
