package gamelibrary

import (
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
	return m
}
