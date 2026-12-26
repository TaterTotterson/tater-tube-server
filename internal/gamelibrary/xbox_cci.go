package gamelibrary

import (
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
)

func isXboxCCI(root *os.Root, rel string) bool {
	f, err := root.Open(rel)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && string(magic[:]) == "CCIM"
}

// Group only siblings. Reject duplicate numbers and gaps instead of mixing
// different images or presenting incomplete sets as stand-alone games.
func xboxCCISets(parts []string, info map[string]fs.FileInfo) map[string][]string {
	groups := map[string][]string{}
	for _, rel := range parts {
		stem, _ := xboxdisc.CCIName(rel)
		key := path.Join(path.Dir(stem), strings.ToLower(path.Base(stem)))
		groups[key] = append(groups[key], rel)
	}
	sets := map[string][]string{}
	for _, group := range groups {
		for _, rel := range group {
			sets[rel] = nil
		}
		if len(group) > xboxdisc.MaxCCIParts {
			continue
		}
		slices.SortFunc(group, func(a, b string) int {
			_, left := xboxdisc.CCIName(a)
			_, right := xboxdisc.CCIName(b)
			return left - right
		})
		valid := true
		for i, rel := range group {
			_, part := xboxdisc.CCIName(rel)
			if part != i+1 || info[rel] == nil {
				valid = false
				break
			}
		}
		if valid {
			sets[group[0]] = group
		}
	}
	return sets
}
