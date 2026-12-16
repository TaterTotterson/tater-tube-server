package gamelibrary

// IDs and aliases follow the Game Center core and native port manifests.
type System struct {
	ID                  string `json:"id"`
	Label               string `json:"label"`
	aliases, extensions []string
}

var Systems = []System{
	{"atari2600", "Atari 2600", []string{"Atari2600", "Atari 2600", "A2600", "2600"}, []string{"a26", "bin", "rom", "zip", "7z"}},
	{"atari5200", "Atari 5200", []string{"Atari5200", "Atari 5200", "A5200", "5200"}, []string{"a52", "bin", "rom", "zip", "7z"}},
	{"atari7800", "Atari 7800", []string{"Atari7800", "Atari 7800", "A7800", "7800"}, []string{"a78", "bin", "rom", "zip", "7z"}},
	{"lynx", "Atari Lynx", []string{"AtariLynx", "Atari Lynx", "Lynx"}, []string{"lnx", "zip", "7z"}},
	{"coleco", "ColecoVision", []string{"ColecoVision", "Coleco", "CV"}, []string{"col", "rom", "bin", "zip", "7z"}},
	{"intellivision", "Intellivision", []string{"Intellivision", "INTV"}, []string{"int", "bin", "rom", "zip", "7z"}},
	{"odyssey2", "Odyssey2", []string{"Odyssey2", "Odyssey 2", "Videopac"}, []string{"o2", "bin", "rom", "zip", "7z"}},
	{"vectrex", "Vectrex", []string{"Vectrex", "VEC"}, []string{"vec", "bin", "rom", "zip", "7z"}},
	{"msx", "MSX", []string{"MSX", "MSX1", "MSX2"}, []string{"rom", "mx1", "mx2", "dsk", "cas", "zip", "7z"}},
	{"nes", "NES", []string{"NES", "Famicom", "FC", "Nintendo Entertainment System"}, []string{"nes", "fds", "zip", "7z"}},
	{"n64", "Nintendo 64", []string{"N64", "Nintendo64", "Nintendo 64"}, []string{"n64", "v64", "z64", "ndd", "bin", "u1", "zip", "7z"}},
	{"sg1000", "SG-1000", []string{"SG1000", "SG-1000", "Sega SG-1000"}, []string{"sg", "zip", "7z"}},
	{"sms", "Master System", []string{"SMS", "Master System", "Sega Master System"}, []string{"sms", "zip", "7z"}},
	{"gamegear", "Game Gear", []string{"GameGear", "Game Gear", "GG"}, []string{"gg", "zip", "7z"}},
	{"genesis", "Genesis", []string{"Genesis", "MegaDrive", "Mega Drive", "MD"}, []string{"md", "gen", "smd", "bin", "zip", "7z"}},
	{"segacd", "Sega CD", []string{"SegaCD", "Sega CD", "MegaCD", "Mega-CD"}, []string{"cue", "chd", "iso", "bin", "zip", "7z"}},
	{"sega32x", "Sega 32X", []string{"32X", "Sega32X", "Sega 32X"}, []string{"32x", "bin", "zip", "7z"}},
	{"gb", "Game Boy", []string{"Gameboy", "Game Boy", "GB"}, []string{"gb", "zip", "7z"}},
	{"gbc", "Game Boy Color", []string{"Gameboy Color", "Game Boy Color", "GBC"}, []string{"gbc", "zip", "7z"}},
	{"gba", "Game Boy Advance", []string{"GBA", "Game Boy Advance"}, []string{"gba", "zip", "7z"}},
	{"pokemonmini", "Pokemon Mini", []string{"PokemonMini", "Pokemon Mini", "PokeMini"}, []string{"min", "zip", "7z"}},
	{"snes", "SNES", []string{"SNES", "Super Nintendo", "SFC", "Super Nintendo Entertainment System"}, []string{"sfc", "smc", "bs", "fig", "zip", "7z"}},
	{"satellaview", "Satellaview", []string{"Satellaview", "BS-X", "BSX"}, []string{"bs", "sfc", "smc", "zip", "7z"}},
	{"pce", "TurboGrafx-16", []string{"TGFX16", "TurboGrafx16", "TurboGrafx-16", "PC Engine", "PCEngine", "PCE"}, []string{"pce", "sgx", "cue", "chd", "zip", "7z"}},
	{"supergrafx", "SuperGrafx", []string{"SuperGrafx", "Super Grafx"}, []string{"sgx", "pce", "zip", "7z"}},
	{"virtualboy", "Virtual Boy", []string{"VirtualBoy", "Virtual Boy", "VB"}, []string{"vb", "vboy", "bin", "zip", "7z"}},
	{"wonderswan", "WonderSwan", []string{"WonderSwan", "Wonder Swan", "WS"}, []string{"ws", "wsc", "zip", "7z"}},
	{"ngp", "Neo Geo Pocket", []string{"NGP", "NGPC", "NeoGeo Pocket", "Neo Geo Pocket", "NeoGeo Pocket Color", "Neo Geo Pocket Color"}, []string{"ngp", "ngc", "zip", "7z"}},
	{"neogeo", "Neo Geo", []string{"NeoGeo", "Neo Geo", "NEOGEO"}, []string{"zip", "7z"}},
	{"fbneo", "Arcade FBNeo", []string{"FBNeo", "FBN", "FinalBurnNeo", "Final Burn Neo", "Arcade"}, []string{"zip", "7z"}},
	{"mame2003", "Arcade MAME 2003", []string{"MAME2003", "MAME 2003", "MAME", "Arcade MAME"}, []string{"zip", "7z"}},
	{"psx", "PlayStation", []string{"PSX", "PS1", "PlayStation", "Playstation", "PlayStation1"}, []string{"cue", "chd", "pbp", "m3u"}},
	{"doom", "Doom", []string{"Doom", "DOOM", "PrBoom"}, []string{"wad", "iwad", "zip", "7z"}},
	{"quake", "Quake", []string{"Quake", "TyrQuake"}, []string{"pak", "zip", "7z"}},
	{"gamecube", "GameCube (ports)", []string{"GameCube", "Nintendo GameCube", "GC"}, []string{"iso", "gcm", "ciso", "gcz", "nfs", "rvz", "wbfs", "wia", "tgc"}},
	{"xbox", "Xbox (ports)", []string{"Xbox", "Xbox Original"}, []string{"iso", "xiso"}},
}
