package gamelibrary

import (
	"path"
	"sort"
	"strconv"
	"strings"
)

// SwitchPackage is a catalog file whose role and title ID came from the
// conventional nsp/base, nsp/updates or nsp/dlc tree and its [titleID][vN]
// filename. The Switch checks the package's actual CNMT before installing it.
type SwitchPackage struct {
	File    File   `json:"file"`
	Role    string `json:"role"`
	TitleID uint64 `json:"titleId"`
	Version uint32 `json:"titleVersion"`
}

type SwitchBundle struct {
	ApplicationID uint64          `json:"applicationId"`
	Packages      []SwitchPackage `json:"packages"`
}

func switchRole(folder string) string {
	parts := strings.Split(strings.ToLower(folder), "/")
	if len(parts) > 0 {
		switch parts[0] {
		case "base":
			return "base"
		case "updates":
			return "update"
		case "dlc":
			return "dlc"
		}
	}
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "nsp" {
			switch parts[i+1] {
			case "base":
				return "base"
			case "updates":
				return "update"
			case "dlc":
				return "dlc"
			}
		}
	}
	return ""
}

func switchFilename(name string) (uint64, uint32, bool) {
	if !strings.EqualFold(path.Ext(name), ".nsp") {
		return 0, 0, false
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	end := strings.LastIndexByte(stem, ']')
	if end < 0 || end != len(stem)-1 {
		return 0, 0, false
	}
	start := strings.LastIndexByte(stem[:end], '[')
	if start < 0 || start+2 >= end || stem[start+1] != 'v' {
		return 0, 0, false
	}
	v, err := strconv.ParseUint(stem[start+2:end], 10, 32)
	if err != nil {
		return 0, 0, false
	}
	stem = strings.TrimSpace(stem[:start])
	end = strings.LastIndexByte(stem, ']')
	if end < 0 || end != len(stem)-1 {
		return 0, 0, false
	}
	start = strings.LastIndexByte(stem[:end], '[')
	if start < 0 || end-start != 17 {
		return 0, 0, false
	}
	id, err := strconv.ParseUint(stem[start+1:end], 16, 64)
	return id, uint32(v), err == nil && id != 0
}

// SwitchBaseGame keeps update and DLC packages out of the Switch's game list.
func SwitchBaseGame(game Game) bool {
	if game.System != "switch" || switchRole(game.Folder) != "base" {
		return false
	}
	for _, file := range game.Files {
		if _, _, ok := switchFilename(file.Name); ok {
			return true
		}
	}
	return false
}

// SwitchBaseApplicationID returns the application ID in a base NSP filename.
// The console still validates the package's CNMT when installing it.
func SwitchBaseApplicationID(game Game) (uint64, bool) {
	if !SwitchBaseGame(game) {
		return 0, false
	}
	for _, file := range game.Files {
		if id, _, ok := switchFilename(file.Name); ok && id&0xfff == 0 {
			return id, true
		}
	}
	return 0, false
}

// SwitchInstallBundle selects the newest update and every matching DLC from
// the same indexed library. It never accepts a client-supplied filesystem path.
func (idx *Index) SwitchInstallBundle(baseFileID string) (SwitchBundle, bool) {
	var base SwitchPackage
	for _, game := range idx.Catalog.Games {
		if !SwitchBaseGame(game) {
			continue
		}
		for _, file := range game.Files {
			if file.ID == baseFileID {
				id, version, ok := switchFilename(file.Name)
				if !ok || id&0xfff != 0 || id > ^uint64(0)-0x1fff {
					return SwitchBundle{}, false
				}
				base = SwitchPackage{File: file, Role: "base", TitleID: id, Version: version}
				break
			}
		}
	}
	if base.File.ID == "" {
		return SwitchBundle{}, false
	}
	bundle := SwitchBundle{ApplicationID: base.TitleID, Packages: []SwitchPackage{base}}
	var update SwitchPackage
	dlc := map[uint64]SwitchPackage{}
	for _, game := range idx.Catalog.Games {
		if game.System != "switch" {
			continue
		}
		role := switchRole(game.Folder)
		if role != "update" && role != "dlc" {
			continue
		}
		for _, file := range game.Files {
			id, version, ok := switchFilename(file.Name)
			if !ok {
				continue
			}
			candidate := SwitchPackage{File: file, Role: role, TitleID: id, Version: version}
			if role == "update" && id == base.TitleID+0x800 &&
				(update.File.ID == "" || version > update.Version) {
				update = candidate
			} else if role == "dlc" && id >= base.TitleID+0x1000 && id <= base.TitleID+0x1fff {
				if old, found := dlc[id]; !found || version > old.Version {
					dlc[id] = candidate
				}
			}
		}
	}
	if update.File.ID != "" {
		bundle.Packages = append(bundle.Packages, update)
	}
	for _, packageFile := range dlc {
		bundle.Packages = append(bundle.Packages, packageFile)
	}
	sort.Slice(bundle.Packages[1:], func(i, j int) bool {
		return bundle.Packages[i+1].TitleID < bundle.Packages[j+1].TitleID
	})
	return bundle, true
}
