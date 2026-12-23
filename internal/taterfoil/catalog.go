package taterfoil

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
)

// Match PhooeyFoil's system names and extensions. An extension alone would
// misclassify Xbox CSOs as PSP files or PlayStation CHDs as Dreamcast discs.
var formats = map[string]struct {
	name string
	exts []string
}{
	"switch":    {"Switch", []string{".nsp", ".xci", ".nsz", ".xcz"}},
	"n64":       {"N64", []string{".z64"}},
	"dreamcast": {"Dreamcast", []string{".chd"}},
	"psp":       {"PSP", []string{".cso"}},
	"gb":        {"Gameboy", []string{".gb"}},
	"gba":       {"GameboyAdvanced", []string{".gba"}},
	"gbc":       {"GameboyColor", []string{".gbc"}},
	"nes":       {"Nintendo", []string{".nes"}},
	"sega32x":   {"Sega32X", []string{".32x"}},
	"gamegear":  {"Gamegear", []string{".gg"}},
	"sms":       {"SegaMasterSystem", []string{".sms"}},
	"genesis":   {"Megadrive", []string{".md"}},
	"snes":      {"Supernintendo", []string{".sfc"}},
}

func format(g gamelibrary.Game) string {
	f, ok := formats[g.System]
	if !ok || len(g.Files) != 1 {
		return ""
	}
	file := g.Files[0]
	if file.Size <= 0 || path.Base(file.Name) != file.Name || !slices.Contains(f.exts, strings.ToLower(path.Ext(file.Name))) {
		return ""
	}
	return f.name
}

// Counts includes compatible retro games even when only Switch is enabled,
// so the dashboard can preview both scopes without changing settings.
func Counts(idx *gamelibrary.Index) map[string]int {
	counts := make(map[string]int)
	if idx != nil {
		for _, g := range idx.Catalog.Games {
			if format(g) != "" {
				counts[g.System]++
			}
		}
	}
	return counts
}

type File struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
}
type Catalog struct {
	Total   int      `json:"total"`
	Files   []File   `json:"files"`
	Themes  []string `json:"themes"`
	Success string   `json:"success"`
}

// Some clients fetch files without the shop's Basic auth header. Bind the
// download grant to one published game and version, never to a directory.
func (s Shop) token(id string, file gamelibrary.File) string {
	mac := hmac.New(sha256.New, s.Secret)
	mac.Write([]byte(id + "\x00" + file.ID + "\x00" + file.Version))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s Shop) Catalog(idx *gamelibrary.Index, base string) Catalog {
	out := Catalog{Success: s.WelcomeMessage(), Files: []File{}, Themes: []string{}}
	if !s.Enabled || idx == nil {
		return out
	}
	for _, g := range idx.Catalog.Games {
		if !s.Retro && g.System != "switch" {
			continue
		}
		system := format(g)
		if system == "" {
			continue
		}
		f := g.Files[0]
		target := base + "/files/" + system + "/" + g.ID + "/" + s.token(g.ID, f) + "/" + strings.ReplaceAll(url.QueryEscape(f.Name), "+", "%20")
		out.Files = append(out.Files, File{target, f.Size})
	}
	out.Total = len(out.Files)
	return out
}

func (s Shop) Resolve(idx *gamelibrary.Index, system, id, token, filename string) (gamelibrary.File, bool) {
	if !s.Enabled || idx == nil {
		return gamelibrary.File{}, false
	}
	game, ok := idx.GameInfo(id)
	if !ok || (!s.Retro && game.System != "switch") {
		return gamelibrary.File{}, false
	}
	game.Files = idx.DownloadFiles(id)
	if system == "" || format(game) != system {
		return gamelibrary.File{}, false
	}
	f := game.Files[0]
	return f, f.Name == filename && hmac.Equal([]byte(token), []byte(s.token(id, f)))
}
