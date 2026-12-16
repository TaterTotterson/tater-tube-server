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
	"nes": "Nintendo_-_Nintendo_Entertainment_System", "snes": "Nintendo_-_Super_Nintendo_Entertainment_System",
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

func (idx *Index) onlineCover(game *Game, base string) {
	repo := coverSystems[game.System]
	if !idx.Settings.OnlineCovers || repo == "" || game.Art != "" || base == "" {
		return
	}
	title := strings.NewReplacer("&", "_", "*", "_", ":", "_", "<", "_", ">", "_", "?", "_", "|", "_").Replace(path.Base(base))
	endpoint := "https://raw.githubusercontent.com/libretro-thumbnails/" + repo + "/master/Named_Boxarts/" + url.PathEscape(title+".png")
	id := hash(endpoint)
	idx.covers[id] = endpoint
	game.Art = id + "-libretro1"
}

var thumbnailClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var thumbnailSlots = make(chan struct{}, 2)

// Artwork is fetched on demand. Never send player credentials to the provider.
func (idx *Index) Cover(ctx context.Context, dir, id string) (*os.File, File, error) {
	endpoint, ok := idx.covers[id]
	if !ok {
		return nil, File{}, fs.ErrNotExist
	}
	file := filepath.Join(dir, "covers", id+".png")
	open := func() (*os.File, File, error) {
		f, err := os.Open(file)
		if err != nil {
			return nil, File{}, err
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
			f.Close()
			return nil, File{}, fs.ErrInvalid
		}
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
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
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
		}
		return nil, File{}, fs.ErrNotExist
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		return nil, File{}, fs.ErrInvalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, File{}, fs.ErrInvalid
	}
	if err := write(file, data); err != nil {
		return nil, File{}, err
	}
	return open()
}
