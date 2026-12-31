package gamelibrary

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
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
	"3ds":        "Nintendo_-_Nintendo_3DS",
	"pcecd":      "NEC_-_PC_Engine_CD_-_TurboGrafx-CD",
	"pcfx":       "NEC_-_PC-FX",
	"saturn":     "Sega_-_Saturn",
	"psp":        "Sony_-_PlayStation_Portable",
	"zxspectrum": "Sinclair_-_ZX_Spectrum",
	"3do":        "The_3DO_Company_-_3DO",
	"nes":        "Nintendo_-_Nintendo_Entertainment_System", "snes": "Nintendo_-_Super_Nintendo_Entertainment_System",
	"n64": "Nintendo_-_Nintendo_64", "gb": "Nintendo_-_Game_Boy", "gba": "Nintendo_-_Game_Boy_Advance",
	"gbc": "Nintendo_-_Game_Boy_Color", "gamecube": "Nintendo_-_GameCube", "wii": "Nintendo_-_Wii", "virtualboy": "Nintendo_-_Virtual_Boy",
	"pokemonmini": "Nintendo_-_Pokemon_Mini", "psx": "Sony_-_PlayStation", "genesis": "Sega_-_Mega_Drive_-_Genesis",
	"gamegear": "Sega_-_Game_Gear", "sms": "Sega_-_Master_System_-_Mark_III", "sega32x": "Sega_-_32X",
	"segacd": "Sega_-_Mega-CD_-_Sega_CD", "sg1000": "Sega_-_SG-1000", "lynx": "Atari_-_Lynx",
	"atari2600": "Atari_-_2600", "atari5200": "Atari_-_5200", "atari7800": "Atari_-_7800",
	"pce": "NEC_-_PC_Engine_-_TurboGrafx_16", "supergrafx": "NEC_-_PC_Engine_SuperGrafx",
	"coleco": "Coleco_-_ColecoVision", "intellivision": "Mattel_-_Intellivision", "vectrex": "GCE_-_Vectrex",
	"wonderswan": "Bandai_-_WonderSwan", "ngp": "SNK_-_Neo_Geo_Pocket", "msx": "Microsoft_-_MSX",
	"neogeo": "SNK_-_Neo_Geo", "xbox": "Microsoft_-_Xbox", "fbneo": "FBNeo_-_Arcade_Games",
}

const (
	maxCoverSize         = 8 << 20
	maxCoverDimension    = 4096
	libretroCoverVersion = "libretro1"
	xbox360CoverVersion  = "x360db1"
	switchCoverVersion   = "nlib1"
	xboxCoverVersion     = "xdb1"
	threeDSCoverVersion  = "nlib3ds1"
	gameTDBCoverVersion  = "gametdb1"
)

type coverSource struct {
	endpoint, fallback, version, fallbackVersion, title string
	// A single cover can serve several games in different folders.
	targets []coverTarget
}

type coverTarget struct {
	source, dest string
}

// Mirror subfolders below the matched system, using the original filename
// rather than Libretro's sanitized search name or a gamelist title.
func coverPath(systemDir, rom string) string {
	name := strings.TrimPrefix(rom, systemDir+"/")
	return path.Join(systemDir, "Tater Tube", "covers", strings.TrimSuffix(name, path.Ext(name))+".png")
}

func libretroCoverURL(system, rel string) string {
	repo := coverSystems[system]
	base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	if repo == "" || base == "" {
		return ""
	}
	title := strings.NewReplacer("&", "_", "*", "_", ":", "_", "<", "_", ">", "_", "?", "_", "|", "_").Replace(base)
	return "https://raw.githubusercontent.com/libretro-thumbnails/" + repo + "/master/Named_Boxarts/" + url.PathEscape(title+".png")
}

func gameTDBCoverURL(game Game) string {
	if (game.System != "gamecube" && game.System != "wii") || game.NativeIDType != "disc_id" || len(game.NativeID) != 6 {
		return ""
	}
	for _, ch := range game.NativeID {
		if !((ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
			return ""
		}
	}
	region := "EN"
	switch game.NativeID[3] {
	case 'E':
		region = "US"
	case 'J':
		region = "JA"
	case 'K':
		region = "KO"
	case 'D':
		region = "DE"
	case 'F':
		region = "FR"
	case 'I':
		region = "IT"
	case 'S':
		region = "ES"
	}
	return "https://art.gametdb.com/wii/cover/" + region + "/" + game.NativeID + ".png"
}

func threeDSCoverURL(game Game) string {
	if game.System != "3ds" || game.NativeIDType != "title_id" || len(game.NativeID) != 16 {
		return ""
	}
	for _, ch := range game.NativeID {
		if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'F')) {
			return ""
		}
	}
	return "https://api.nlib.cc/ctr/" + game.NativeID + "/icon"
}

func (idx *Index) onlineCover(game *Game, systemDir, rel string) {
	var endpoint, fallback, version, fallbackVersion string
	if game.System == "xbox360" {
		if game.XboxTitleID == 0 {
			return
		}
		art := fmt.Sprintf("titles/%08X/artwork/boxart.jpg", game.XboxTitleID)
		endpoint = "https://xenia-manager.github.io/x360db/" + art
		fallback = "https://raw.githubusercontent.com/xenia-manager/x360db/main/" + art
		version = xbox360CoverVersion
	} else if game.System == "switch" {
		applicationID, ok := SwitchBaseApplicationID(*game)
		if !ok {
			return
		}
		endpoint = fmt.Sprintf("https://api.nlib.cc/nx/%016X/icon/256", applicationID)
		version = switchCoverVersion
	} else if game.System == "xbox" {
		endpoint = xboxCoverURL(game.XboxTitleID)
		if endpoint != "" {
			fallback = libretroCoverURL(game.System, rel)
			fallbackVersion = libretroCoverVersion
			version = xboxCoverVersion
		} else {
			endpoint = libretroCoverURL(game.System, rel)
			version = libretroCoverVersion
		}
	} else if game.System == "gamecube" || game.System == "wii" {
		endpoint = gameTDBCoverURL(*game)
		if endpoint != "" {
			fallback = libretroCoverURL(game.System, rel)
			fallbackVersion = libretroCoverVersion
			version = gameTDBCoverVersion
		} else {
			endpoint = libretroCoverURL(game.System, rel)
			version = libretroCoverVersion
		}
	} else if game.System == "3ds" {
		endpoint = threeDSCoverURL(*game)
		if endpoint != "" {
			fallback = libretroCoverURL(game.System, rel)
			fallbackVersion = libretroCoverVersion
			version = threeDSCoverVersion
		} else {
			endpoint = libretroCoverURL(game.System, rel)
			version = libretroCoverVersion
		}
	} else {
		endpoint = libretroCoverURL(game.System, rel)
		version = libretroCoverVersion
	}
	if endpoint == "" {
		return
	}
	source := rel
	if archive := idx.packed[rel]; archive != nil {
		source = archive.Rel
	} else if archived, ok := idx.cachedPaks[rel]; ok {
		source = archived.Rel
	}
	id := hash(endpoint)
	src := idx.covers[id]
	src.endpoint, src.fallback, src.version, src.fallbackVersion, src.title = endpoint, fallback, version, fallbackVersion, game.Title
	src.targets = append(src.targets, coverTarget{source, coverPath(systemDir, rel)})
	idx.artwork.stats.Eligible++
	idx.covers[id] = src
	game.Art = id + "-" + version
}

var thumbnailClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var thumbnailSlots = make(chan struct{}, 2)

var errLookupBusy = errors.New("cover lookup busy")

// Coalesce simultaneous requests. A preview lives only for the duration of
// the response. When saving is enabled, never mask a failed library write.
func (idx *Index) Cover(ctx context.Context, dir, id string) (io.ReadCloser, File, error) {
	data, err := idx.resolveCover(ctx, dir, id, false)
	if err != nil {
		return nil, File{}, err
	}
	return io.NopCloser(bytes.NewReader(data)), File{id, "cover.png", int64(len(data)), idx.covers[id].version}, nil
}

func (idx *Index) resolveCover(ctx context.Context, dir, id string, waitForSlot bool) ([]byte, error) {
	src, ok := idx.covers[id]
	if !ok {
		return nil, fs.ErrNotExist
	}
	value, err, _ := idx.artwork.requests.Do(id, func() (any, error) {
		idx.artwork.start(id, src.title)
		data, err := idx.coverData(ctx, dir, id, src, waitForSlot)
		if err == nil {
			err = ctx.Err()
		}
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
		return nil, err
	}
	return value.([]byte), nil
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

func (idx *Index) coverData(ctx context.Context, dir, id string, src coverSource, waitForSlot bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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
	if waitForSlot {
		select {
		case thumbnailSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		select {
		case thumbnailSlots <- struct{}{}:
		default:
			return nil, errLookupBusy
		}
	}
	defer func() { <-thumbnailSlots }()
	data, err := downloadCover(ctx, src.endpoint, src.version)
	if err != nil && src.fallback != "" && ctx.Err() == nil {
		fallbackVersion := src.fallbackVersion
		if fallbackVersion == "" {
			fallbackVersion = src.version
		}
		fallbackData, fallbackErr := downloadCover(ctx, src.fallback, fallbackVersion)
		switch {
		case fallbackErr == nil:
			return fallbackData, nil
		case !errors.Is(fallbackErr, fs.ErrNotExist):
			return nil, fallbackErr
		}
	}
	if errors.Is(err, fs.ErrNotExist) && ctx.Err() == nil {
		_ = write(miss, nil)
	}
	return data, err
}

func downloadCover(ctx context.Context, endpoint, version string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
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
			return nil, fs.ErrNotExist
		}
		return nil, errors.New("cover provider unavailable")
	}
	if version == xbox360CoverVersion || version == switchCoverVersion || version == xboxCoverVersion || version == threeDSCoverVersion {
		return readXbox360Cover(resp.Body)
	}
	return readCover(resp.Body)
}

func readCoverBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxCoverSize+1))
	if err != nil || len(data) > maxCoverSize {
		return nil, fs.ErrInvalid
	}
	return data, nil
}

func readCover(r io.Reader) ([]byte, error) {
	data, err := readCoverBytes(r)
	if err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > maxCoverDimension || cfg.Height > maxCoverDimension {
		return nil, fs.ErrInvalid
	}
	return data, nil
}

func readXbox360Cover(r io.Reader) ([]byte, error) {
	data, err := readCoverBytes(r)
	if err != nil {
		return nil, err
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// Some upstream files use a .jpg name for PNG content.
		return readCover(bytes.NewReader(data))
	}
	if cfg.Width > maxCoverDimension || cfg.Height > maxCoverDimension {
		return nil, fs.ErrInvalid
	}
	image, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fs.ErrInvalid
	}
	var output bytes.Buffer
	if err := png.Encode(&output, image); err != nil || output.Len() > maxCoverSize {
		return nil, fs.ErrInvalid
	}
	return output.Bytes(), nil
}

// Run after publishing the catalog so a large library can be used immediately.
func (idx *Index) downloadCovers(ctx context.Context, dir string) {
	for id := range idx.covers {
		for {
			if ctx.Err() != nil {
				return
			}
			if _, err := idx.resolveCover(ctx, dir, id, true); !errors.Is(err, errLookupBusy) {
				break
			}
			// A matching player request may have found both network slots busy.
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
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
	fi, err := root.Lstat(t.source)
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
