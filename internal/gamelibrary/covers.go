package gamelibrary

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/artwork"
)

// System repository names used by the optional Libretro thumbnail service.
// Only a platform and the sanitized filename stem leave the server.
var coverSystems = map[string]string{
	"snesmsu1":   "Nintendo_-_Super_Nintendo_Entertainment_System",
	"amiga":      "Commodore_-_Amiga",
	"amstradcpc": "Amstrad_-_CPC",
	"atari800":   "Atari_-_8-bit_Family",
	"atarist":    "Atari_-_ST",
	"jaguar":     "Atari_-_Jaguar",
	"c64":        "Commodore_-_64",
	"dreamcast":  "Sega_-_Dreamcast",
	"neogeocd":   "SNK_-_Neo_Geo_CD",
	"nds":        "Nintendo_-_Nintendo_DS",
	"pcecd":      "NEC_-_PC_Engine_CD_-_TurboGrafx-CD",
	"pcfx":       "NEC_-_PC-FX",
	"saturn":     "Sega_-_Saturn",
	"psp":        "Sony_-_PlayStation_Portable",
	"zxspectrum": "Sinclair_-_ZX_Spectrum",
	"3do":        "The_3DO_Company_-_3DO",
	"nes":        "Nintendo_-_Nintendo_Entertainment_System", "snes": "Nintendo_-_Super_Nintendo_Entertainment_System",
	"n64": "Nintendo_-_Nintendo_64", "gb": "Nintendo_-_Game_Boy", "gba": "Nintendo_-_Game_Boy_Advance",
	"gbc": "Nintendo_-_Game_Boy_Color", "gamecube": "Nintendo_-_GameCube", "virtualboy": "Nintendo_-_Virtual_Boy",
	"pokemonmini": "Nintendo_-_Pokemon_Mini", "psx": "Sony_-_PlayStation", "genesis": "Sega_-_Mega_Drive_-_Genesis",
	"gamegear": "Sega_-_Game_Gear", "sms": "Sega_-_Master_System_-_Mark_III", "sega32x": "Sega_-_32X",
	"segacd": "Sega_-_Mega-CD_-_Sega_CD", "sg1000": "Sega_-_SG-1000", "lynx": "Atari_-_Lynx",
	"atari2600": "Atari_-_2600", "atari5200": "Atari_-_5200", "atari7800": "Atari_-_7800",
	"pce": "NEC_-_PC_Engine_-_TurboGrafx_16", "supergrafx": "NEC_-_PC_Engine_SuperGrafx",
	"coleco": "Coleco_-_ColecoVision", "intellivision": "Mattel_-_Intellivision", "vectrex": "GCE_-_Vectrex",
	"wonderswan": "Bandai_-_WonderSwan", "ngp": "SNK_-_Neo_Geo_Pocket", "msx": "Microsoft_-_MSX",
	"neogeo": "SNK_-_Neo_Geo", "xbox": "Microsoft_-_Xbox", "fbneo": "FBNeo_-_Arcade_Games",
}

const maxCoverSize = 8 << 20

type coverSource struct {
	endpoint, title string
	// A single Libretro URL can serve several ROMs in different folders.
	targets []coverTarget
}

type coverTarget struct {
	rom, dest string
}

// Mirror subfolders below the matched system, using the original filename
// rather than Libretro's sanitized search name or a gamelist title.
func coverPath(systemDir, rom string) string {
	name := strings.TrimPrefix(rom, systemDir+"/")
	return path.Join(systemDir, "Tater Tube", "covers", strings.TrimSuffix(name, path.Ext(name))+".png")
}

func (idx *Index) onlineCover(game *Game, systemDir, rel string) {
	repo := coverSystems[game.System]
	base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	if repo == "" || base == "" {
		return
	}
	title := strings.NewReplacer("&", "_", "*", "_", ":", "_", "<", "_", ">", "_", "?", "_", "|", "_").Replace(base)
	endpoint := "https://raw.githubusercontent.com/libretro-thumbnails/" + repo + "/master/Named_Boxarts/" + url.PathEscape(title+".png")
	id := hash(endpoint)
	src := idx.covers[id]
	src.endpoint = endpoint
	src.title = game.Title
	src.targets = append(src.targets, coverTarget{rel, coverPath(systemDir, rel)})
	idx.artwork.stats.Eligible++
	idx.covers[id] = src
	game.Art = id + "-libretro1"
}

var thumbnailClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var thumbnailSlots = make(chan struct{}, 2)

var errLookupBusy = errors.New("cover lookup busy")

// Coalesce simultaneous requests. A preview lives only for the duration of
// the response. When saving is enabled, never mask a failed library write.
func (idx *Index) Cover(ctx context.Context, dir, id string) (io.ReadCloser, File, error) {
	src, ok := idx.covers[id]
	if !ok {
		return nil, File{}, fs.ErrNotExist
	}
	value, err, _ := idx.artwork.requests.Do(id, func() (any, error) {
		idx.artwork.start(id, src.title)
		data, err := idx.coverData(ctx, dir, id, src)
		found := 0
		if err == nil {
			found = len(src.targets)
			if idx.Settings.SaveCovers {
				found, err = idx.saveCover(src, data)
			}
		}
		idx.artwork.finish(id, src, found, err)
		return data, err
	})
	if err != nil {
		return nil, File{}, err
	}
	data := value.([]byte)
	return io.NopCloser(bytes.NewReader(data)), File{id, "cover.png", int64(len(data)), "libretro1"}, nil
}

func readCoverFile(dir, rel string) ([]byte, error) {
	f, err := os.OpenInRoot(dir, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	return readCover(f)
}

func (idx *Index) coverData(ctx context.Context, dir, id string, src coverSource) ([]byte, error) {
	// Newly saved files become regular local art on the next scan.
	if idx.Settings.SaveCovers {
		for _, target := range src.targets {
			if data, err := readCoverFile(idx.Settings.Root, target.dest); err == nil {
				return data, nil
			}
		}
	}
	cache := filepath.Join(dir, "covers")
	// Existing downloads from older versions can seed the library. Only a
	// provider miss marker is ever written to this directory now.
	if data, err := readCoverFile(cache, id+".png"); err == nil {
		return data, nil
	}
	miss := filepath.Join(cache, id+".png.miss")
	if st, err := os.Stat(miss); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		return nil, fs.ErrNotExist
	}
	select {
	case thumbnailSlots <- struct{}{}:
		defer func() { <-thumbnailSlots }()
	default:
		return nil, errLookupBusy
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src.endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := thumbnailClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			_ = write(miss, nil)
			return nil, fs.ErrNotExist
		}
		return nil, errors.New("cover provider unavailable")
	}
	return readCover(resp.Body)
}

func readCover(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxCoverSize+1))
	if err != nil || len(data) > maxCoverSize {
		return nil, fs.ErrInvalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, fs.ErrInvalid
	}
	return data, nil
}

// Save and scan also covers games already cached by a player. Never contact
// Libretro during a scan, or copy an unrecognized cache entry into a ROM tree.
func (idx *Index) saveCachedCovers(dir string) {
	if len(idx.covers) == 0 {
		return
	}
	cache := filepath.Join(dir, "covers")
	entries, err := os.ReadDir(cache)
	if err != nil {
		return
	}
	for _, e := range entries {
		id, pngFile := strings.CutSuffix(e.Name(), ".png")
		src, ok := idx.covers[id]
		if !pngFile || !ok || !e.Type().IsRegular() {
			continue
		}
		data, err := readCoverFile(cache, e.Name())
		if err != nil {
			continue
		}
		idx.artwork.start(id, src.title)
		found, err := idx.saveCover(src, data)
		idx.artwork.finish(id, src, found, err)
	}
}

func (idx *Index) saveCover(src coverSource, data []byte) (int, error) {
	root, err := os.OpenRoot(idx.Settings.Root)
	if err != nil {
		return 0, artwork.CannotWrite(idx.Settings.Root, err)
	}
	defer root.Close()
	var first error
	saved := 0
	for _, target := range src.targets {
		if err := target.save(root, data); err != nil {
			if first == nil {
				first = artwork.CannotWrite(filepath.Join(idx.Settings.Root, path.Dir(target.dest)), err)
			}
		} else {
			saved++
		}
	}
	return saved, first
}

func (t coverTarget) save(root *os.Root, data []byte) error {
	fi, err := root.Lstat(t.rom)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	// Reject links even inside the library. A symlink to a user's art
	// directory must never redirect a Tater Tube write.
	dir := "."
	for part := range strings.SplitSeq(path.Dir(t.dest), "/") {
		dir = path.Join(dir, part)
		fi, err := root.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			if err = root.Mkdir(dir, 0755); err == nil {
				continue
			}
			fi, err = root.Lstat(dir)
		}
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fs.ErrInvalid
		}
	}
	// Avoid opening a saved cover for writing, even on a read-only share.
	if info, err := root.Lstat(t.dest); err == nil {
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fs.ErrInvalid
		}
		_, readErr := readCoverFile(root.Name(), t.dest)
		return readErr
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(t.dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(t.dest)
	}
	return err
}

// PixelSourceVersion treats a saved Libretro sidecar and its online
// lookup as the same input for this game. User artwork keeps its file revision.
func (idx *Index) PixelSourceVersion(art string) string {
	id, version, _ := strings.Cut(art, "-")
	if version == "libretro1" || strings.Contains("/"+idx.files[id].rel, "/Tater Tube/covers/") {
		return "libretro1"
	}
	return art
}

// PixelLocation mirrors a game's folder below its matched system without
// exposing the ROM's path to a renderer or adding a file to the catalog.
func (idx *Index) PixelLocation(id string) (dir, name string, ok bool) {
	g := idx.games[id]
	if g == nil || len(g.Files) == 0 {
		return "", "", false
	}
	f, ok := idx.files[g.Files[0].ID]
	if !ok {
		return "", "", false
	}
	system := path.Dir(f.rel)
	if g.Folder != "" {
		system = strings.TrimSuffix(strings.TrimSuffix(system, g.Folder), "/")
	}
	return path.Join(system, "Tater Pixel", g.Folder), path.Base(f.rel), true
}
