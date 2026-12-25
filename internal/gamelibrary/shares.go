package gamelibrary

import (
	"context"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

// MiSTer loads games under games/<internal core name>.
var misterCore = map[string]string{
	"amiga": "Minimig", "atari2600": "ATARI2600", "atari5200": "ATARI5200",
	"atari7800": "ATARI7800", "atari800": "ATARI800", "atarist": "AtariST",
	"c64": "C64", "coleco": "Coleco", "gb": "GAMEBOY", "gbc": "GAMEBOY", "gba": "GBA",
	"genesis": "Genesis", "intellivision": "Intellivision", "lynx": "AtariLynx",
	"msx": "MSX", "neogeo": "NEOGEO", "nes": "NES", "odyssey2": "ODYSSEY2",
	"pce": "TGFX16", "pcecd": "TGFX16", "supergrafx": "TGFX16", "psx": "PSX",
	"saturn": "Saturn", "sega32x": "S32X", "segacd": "MegaCD", "sms": "SMS",
	"gamegear": "SMS", "sg1000": "SMS", "snes": "SNES", "snesmsu1": "SNES",
	"satellaview": "SNES", "vectrex": "VECTREX", "wonderswan": "WonderSwan", "zxspectrum": "Spectrum",
}

type ConsoleFile struct {
	Path     string    // Share-relative filename.
	File     File      // Indexed game file.
	Modified time.Time // Source modification time, when available.
}

func (f File) sourceModTime() time.Time {
	// Loose file versions contain the source timestamp and size. Packed
	// members use a digest, which has no timestamp to report.
	sep := strings.LastIndexByte(f.Version, '-')
	if sep > 0 {
		if stamp, err := strconv.ParseInt(f.Version[:sep], 16, 64); err == nil {
			return time.Unix(0, stamp)
		}
	}
	return time.Time{}
}

func visibleSharePath(rel string) bool {
	if !safe(rel) {
		return false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func (idx *Index) gameFolder(game Game) string {
	rel := path.Dir(idx.files[game.Files[0].ID].rel)
	if game.Folder != "" {
		if rel == game.Folder {
			return "."
		}
		rel = strings.TrimSuffix(rel, "/"+game.Folder)
	}
	return rel
}

// MiSTerFiles uses the same accepted games and system assignments as the
// player catalog. Preserve the paths of tracks and package data files.
func (idx *Index) MiSTerFiles() []ConsoleFile {
	var shares []ConsoleFile
	coreFolders := make(map[string]map[string]bool)
	for _, game := range idx.Catalog.Games {
		core := misterCore[game.System]
		if core == "" || len(game.Files) == 0 {
			continue
		}
		if coreFolders[core] == nil {
			coreFolders[core] = make(map[string]bool)
		}
		coreFolders[core][idx.gameFolder(game)] = true
	}
	for _, game := range idx.Catalog.Games {
		if len(game.Files) == 0 {
			continue
		}
		core := misterCore[game.System]
		if core == "" {
			continue
		}
		folder := idx.gameFolder(game)
		for _, file := range game.Files {
			rel := idx.files[file.ID].rel
			if !visibleSharePath(rel) {
				continue
			}
			if len(coreFolders[core]) == 1 && folder != "." {
				rel = strings.TrimPrefix(rel, folder+"/")
			}
			target := path.Join("games", core, rel)
			shares = append(shares, ConsoleFile{Path: target, File: file, Modified: file.sourceModTime()})
		}
	}
	return shares
}

func (idx *Index) OpenConsoleFile(ctx context.Context, id string, cache *taterpak.Store) (taterpak.ReadHandle, File, error) {
	return idx.download(ctx, id, cache, true)
}
