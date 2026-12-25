package gamelibrary

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/netiso"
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
	Raw      string    // Relative source of an extracted Xbox 360 game file.
	File     File      // Indexed game file, when Raw is empty.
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

// ConsoleShares uses the same accepted games and system assignments as the
// player catalog. Preserve the paths of tracks and package data files.
func (idx *Index) ConsoleShares() map[string][]ConsoleFile {
	shares := make(map[string][]ConsoleFile)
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
		switch game.System {
		case "xbox":
			for _, file := range game.Files {
				rel := idx.files[file.ID].rel
				if visibleSharePath(rel) && slices.Contains([]string{"iso", "xiso", "cso"}, ext(rel)) {
					shares[""] = append(shares[""], ConsoleFile{Path: rel, File: file, Modified: file.sourceModTime()})
				}
			}
		case "xbox360":
			if !xboxPackagePath(idx.files[game.Files[0].ID].rel) {
				continue
			}
			for _, file := range game.Files {
				rel := idx.files[file.ID].rel
				if visibleSharePath(rel) {
					shares[netiso.ConnectXPath] = append(shares[netiso.ConnectXPath], ConsoleFile{Path: rel, File: file, Modified: file.sourceModTime()})
				}
			}
		default:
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
				shares[netiso.MiSTerPath] = append(shares[netiso.MiSTerPath], ConsoleFile{Path: target, File: file, Modified: file.sourceModTime()})
			}
		}
	}
	shares[netiso.ConnectXPath] = append(shares[netiso.ConnectXPath], idx.extractedXbox360()...)
	return shares
}

func (idx *Index) extractedXbox360() []ConsoleFile {
	systems := make(map[string]string, len(idx.Folders))
	hasXbox360 := false
	for _, folder := range idx.Folders {
		system := idx.Settings.Mappings[folder.Path]
		if system == "" {
			system = folder.Match
		}
		if system != "" {
			systems[folder.Path] = system
			hasXbox360 = hasXbox360 || system == "xbox360"
		}
	}
	if !hasXbox360 {
		return nil
	}
	xbox360 := func(dir string) bool {
		for {
			if system := systems[dir]; system != "" {
				return system == "xbox360"
			}
			if dir == "." {
				return false
			}
			dir = path.Dir(dir)
		}
	}
	games := make(map[string]bool)
	for dir, listing := range idx.dirs {
		if !xbox360(dir) {
			continue
		}
		for _, entry := range listing.entries {
			if entry.Type().IsRegular() && strings.EqualFold(entry.Name(), "default.xex") {
				games[dir] = true
				break
			}
		}
	}
	if len(games) == 0 {
		return nil
	}
	var files []ConsoleFile
	for dir, listing := range idx.dirs {
		if !xbox360(dir) {
			continue
		}
		for parent := dir; ; parent = path.Dir(parent) {
			if games[parent] {
				for _, entry := range listing.entries {
					rel := path.Join(dir, entry.Name())
					if entry.Type().IsRegular() && visibleSharePath(rel) && ext(rel) != "tpak" {
						files = append(files, ConsoleFile{Path: rel, Raw: rel})
					}
				}
				break
			}
			if parent == "." {
				break
			}
		}
	}
	return files
}

func (idx *Index) OpenConsoleFile(ctx context.Context, id string, cache *taterpak.Store) (taterpak.ReadHandle, File, error) {
	return idx.download(ctx, id, cache, true)
}
