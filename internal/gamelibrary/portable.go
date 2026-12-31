package gamelibrary

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

// Export catalog text only. Host paths, URLs, play history and save IDs are
// local to this installation and must not travel with a shared archive.
func packMetadata(g Game) taterpak.Metadata {
	text := func(s string) string { return strings.Join(strings.FieldsFunc(s, unicode.IsControl), " ") }
	m := taterpak.Metadata{System: g.System, Title: text(g.Title), Region: text(g.Region), Year: g.Year,
		Genre: text(g.Genre), Developer: text(g.Developer), Publisher: text(g.Publisher), Description: text(g.Description)}
	if s := lookup(g.System); s != nil {
		m.SystemName = s.Label
		switch g.System {
		case "nes", "snes", "xbox":
			m.SystemName = "" // let the writer expand the UI label
		}
	}
	if g.NativeIDType != "" && g.NativeID != "" {
		m.NativeIDType, m.NativeID = g.NativeIDType, g.NativeID
	}
	if (g.System == "xbox" || g.System == "xbox360") && g.XboxTitleID != 0 {
		m.NativeIDType, m.NativeID = "title_id", fmt.Sprintf("%08X", g.XboxTitleID)
	} else if g.System == "switch" {
		for _, file := range g.Files {
			if id, _, ok := switchFilename(path.Base(file.Name)); ok {
				m.NativeIDType, m.NativeID = "title_id", fmt.Sprintf("%016X", id)
				break
			}
		}
	}
	return m
}
