package gamelibrary

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
)

// Read only the certificate needed to identify artwork. Failed or packed
// disc reads fall back to the existing filename-based cover lookup.
func (idx *Index) xboxDiscTitleID(game Game) uint32 {
	if len(game.Files) == 0 {
		return 0
	}
	first := idx.files[game.Files[0].ID]
	if first.rel == "" || idx.packed[first.rel] != nil || idx.cachedPaks[first.rel].Rel != "" {
		return 0
	}
	root, err := os.OpenRoot(idx.Settings.Root)
	if err != nil {
		return 0
	}
	defer root.Close()
	if strings.EqualFold(ext(first.rel), "cci") {
		sources := make([]io.ReaderAt, 0, len(game.Files))
		lengths := make([]int64, 0, len(game.Files))
		opened := make([]*os.File, 0, len(game.Files))
		defer func() {
			for _, file := range opened {
				file.Close()
			}
		}()
		for _, item := range game.Files {
			file, err := root.Open(idx.files[item.ID].rel)
			if err != nil {
				return 0
			}
			opened = append(opened, file)
			sources = append(sources, file)
			lengths = append(lengths, item.Size)
		}
		index, err := xboxdisc.IndexCCI(sources, lengths)
		if err != nil {
			return 0
		}
		image := index.Image(sources)
		layout, err := xboxdisc.Parse(image, image.Size())
		if err != nil {
			return 0
		}
		id, _ := layout.TitleID(image)
		return id
	}
	file, err := root.Open(first.rel)
	if err != nil {
		return 0
	}
	defer file.Close()
	layout, err := xboxdisc.Parse(file, first.file.Size)
	if err != nil {
		return 0
	}
	id, _ := layout.TitleID(file)
	return id
}

func xboxCoverURL(id uint32) string {
	publisher := [2]byte{byte(id >> 24), byte(id >> 16)}
	for _, letter := range publisher {
		if letter < 'A' || letter > 'Z' {
			return ""
		}
	}
	if id&0xffff == 0 {
		return ""
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/xemu-project/xdb/main/titles/%c%c/%03d/cover_front.jpg", publisher[0], publisher[1], id&0xffff)
}
