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
	endpoint string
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
	if idx.Settings.SaveCovers {
		src.targets = append(src.targets, coverTarget{rel, coverPath(systemDir, rel)})
	}
	idx.covers[id] = src
	game.Art = id + "-libretro1"
}

var thumbnailClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var thumbnailSlots = make(chan struct{}, 2)

// Artwork is fetched on demand. Never send player credentials to the provider.
func (idx *Index) Cover(ctx context.Context, dir, id string) (*os.File, File, error) {
	src, ok := idx.covers[id]
	if !ok {
		return nil, File{}, fs.ErrNotExist
	}
	cache := filepath.Join(dir, "covers")
	file := filepath.Join(cache, id+".png")
	open := func() (*os.File, File, error) {
		f, err := os.OpenInRoot(cache, id+".png")
		if err != nil {
			return nil, File{}, err
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxCoverSize {
			f.Close()
			return nil, File{}, fs.ErrInvalid
		}
		idx.saveCover(src, f)
		return f, File{id, "cover.png", info.Size(), "libretro1"}, nil
	}
	if f, meta, err := open(); err == nil {
		return f, meta, nil
	}
	if st, err := os.Stat(file + ".miss"); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		return nil, File{}, fs.ErrNotExist
	}
	select {
	case thumbnailSlots <- struct{}{}:
		defer func() { <-thumbnailSlots }()
	default:
		return nil, File{}, errors.New("cover lookup busy")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src.endpoint, nil)
	if err != nil {
		return nil, File{}, err
	}
	resp, err := thumbnailClient.Do(req)
	if err != nil {
		return nil, File{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			_ = write(file+".miss", nil)
			return nil, File{}, fs.ErrNotExist
		}
		return nil, File{}, errors.New("cover provider unavailable")
	}
	data, err := readCover(resp.Body)
	if err != nil {
		return nil, File{}, err
	}
	if err := write(file, data); err != nil {
		return nil, File{}, err
	}
	return open()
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
		f, err := os.OpenInRoot(cache, e.Name())
		if err != nil {
			continue
		}
		idx.saveCover(src, f)
		f.Close()
	}
}

// Library copies are best effort. The server cache still serves the player
// if a NAS is read-only, offline, or already has a file at the destination.
func (idx *Index) saveCover(src coverSource, cached *os.File) {
	if len(src.targets) == 0 {
		return
	}
	root, err := os.OpenRoot(idx.Settings.Root)
	if err != nil {
		return
	}
	defer root.Close()
	var data []byte
	for _, target := range src.targets {
		if _, err := root.Lstat(target.dest); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if data == nil {
			// Revalidate cached files without consuming the player's stream.
			data, err = readCover(io.NewSectionReader(cached, 0, maxCoverSize+1))
			if err != nil {
				return
			}
		}
		target.save(root, data)
	}
}

func (t coverTarget) save(root *os.Root, data []byte) {
	if fi, err := root.Lstat(t.rom); err != nil || !fi.Mode().IsRegular() {
		return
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
		if err != nil || !fi.IsDir() {
			return
		}
	}
	f, err := root.OpenFile(t.dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		_ = root.Remove(t.dest)
	}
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
