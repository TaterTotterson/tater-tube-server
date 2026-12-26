package gamelibrary

import (
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/gameshare"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

type Packing struct {
	Operation   string                 `json:"operation,omitempty"`
	System      string                 `json:"system,omitempty"`
	Running     bool                   `json:"running"`
	Refreshing  bool                   `json:"refreshing,omitempty"`
	Canceled    bool                   `json:"canceled"`
	Current     string                 `json:"current"`
	Progress    *taterpak.PackProgress `json:"progress,omitempty"`
	Failure     string                 `json:"failure"`
	Warning     string                 `json:"warning,omitempty"`
	Mode        string                 `json:"mode"`
	Total       int                    `json:"total"`
	Packed      int                    `json:"packed"`
	Skipped     int                    `json:"skipped"`
	Failed      int                    `json:"failed"`
	SourceBytes int64                  `json:"sourceBytes"`
	PackedBytes int64                  `json:"packedBytes"`
}

func (l *Library) StopPacking() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopPack != nil {
		l.stopPack()
	}
}

func overlaps(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

func (cfg Settings) checkCache() error {
	if cfg.TaterPak.Directory == "" {
		return nil
	}
	for _, src := range []string{cfg.Root, cfg.BIOS, gameshare.MiSTerRoot, "/run/tatermount"} {
		if src != "" && overlaps(src, cfg.TaterPak.Directory) {
			return errors.New("choose a TaterPak cache outside the ROM, BIOS and shared folders")
		}
	}
	return nil
}

// Skip unsupported multi-track sets rather than publish a partial game.
func (idx *Index) packFiles(g Game) []string {
	if len(g.Files) < 1 {
		return nil
	}
	var rels []string
	for _, f := range g.Files {
		e := idx.files[f.ID]
		if idx.IsPacked(f.ID) || e.root != idx.Settings.Root {
			return nil
		}
		rels = append(rels, e.rel)
	}
	first := rels[0]
	if g.System == "xbox" && ext(first) == "cci" {
		return rels
	}
	if len(rels) > 2 {
		return nil
	}
	if len(rels) == 2 {
		if ext(first) != "cue" || ext(rels[1]) != "bin" || strings.TrimSuffix(first, path.Ext(first)) != strings.TrimSuffix(rels[1], path.Ext(rels[1])) {
			return nil
		}
	} else if ext(first) == "cue" || ext(first) == "m3u" || ext(first) == "gdi" {
		return nil
	}
	return rels
}
