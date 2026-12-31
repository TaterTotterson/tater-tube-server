package gamelibrary

import (
	"encoding/binary"
	"fmt"
	"os"
)

// Read only the headers needed for native IDs. Unsupported disc containers and
// invalid headers keep the existing filename-based artwork path.
func (idx *Index) looseNativeID(root *os.Root, game Game) (string, string) {
	if len(game.Files) == 0 {
		return "", ""
	}
	first := idx.files[game.Files[0].ID]
	if first.rel == "" || idx.packed[first.rel] != nil || idx.cachedPaks[first.rel].Rel != "" {
		return "", ""
	}
	suffix := ext(first.rel)
	switch game.System {
	case "3ds":
		if suffix != "3ds" && suffix != "cxi" && suffix != "cia" {
			return "", ""
		}
	case "nds", "gba":
		if suffix != game.System {
			return "", ""
		}
	case "gamecube":
		if suffix != "iso" && suffix != "gcm" {
			return "", ""
		}
	case "wii":
		if suffix != "iso" {
			return "", ""
		}
	default:
		return "", ""
	}
	f, err := root.Open(first.rel)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	var header [0x200]byte
	n := min(int64(len(header)), first.file.Size)
	if n <= 0 {
		return "", ""
	}
	if _, err := f.ReadAt(header[:n], 0); err != nil {
		return "", ""
	}
	h := header[:n]
	code := func(b []byte) bool {
		for _, ch := range b {
			if !((ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
				return false
			}
		}
		return true
	}
	switch game.System {
	case "3ds":
		if suffix == "cia" && len(h) >= 0x20 && binary.LittleEndian.Uint32(h[:4]) == 0x2020 {
			cert := int64(binary.LittleEndian.Uint32(h[8:12]))
			ticket := int64(binary.LittleEndian.Uint32(h[12:16]))
			tmd := int64(binary.LittleEndian.Uint32(h[16:20]))
			align := func(v int64) int64 { return (v + 0x3f) &^ 0x3f }
			start := align(align(align(0x2020)+cert) + ticket)
			if tmd < 0x204 || start > first.file.Size || tmd > first.file.Size-start {
				return "", ""
			}
			var signature [4]byte
			if _, err := f.ReadAt(signature[:], start); err != nil {
				return "", ""
			}
			var signedSize int64
			switch binary.BigEndian.Uint32(signature[:]) {
			case 0x10003, 0x10000:
				signedSize = 0x240
			case 0x10004, 0x10001:
				signedSize = 0x140
			}
			if signedSize == 0 || signedSize+0xc4 > tmd {
				return "", ""
			}
			var id [8]byte
			if _, err := f.ReadAt(id[:], start+signedSize+0x4c); err != nil || binary.BigEndian.Uint64(id[:]) == 0 {
				return "", ""
			}
			return "title_id", fmt.Sprintf("%016X", binary.BigEndian.Uint64(id[:]))
		}
		if len(h) >= 0x120 && string(h[0x100:0x104]) == "NCSD" {
			if id := binary.LittleEndian.Uint64(h[0x108:0x110]); id != 0 {
				return "title_id", fmt.Sprintf("%016X", id)
			}
		}
		if len(h) >= 0x120 && string(h[0x100:0x104]) == "NCCH" {
			if id := binary.LittleEndian.Uint64(h[0x118:0x120]); id != 0 {
				return "title_id", fmt.Sprintf("%016X", id)
			}
		}
	case "nds":
		if len(h) >= 0x160 && code(h[0xc:0x10]) &&
			crc16Native(h[0xc0:0x15c]) == binary.LittleEndian.Uint16(h[0x15c:0x15e]) &&
			crc16Native(h[:0x15e]) == binary.LittleEndian.Uint16(h[0x15e:0x160]) {
			return "game_code", string(h[0xc:0x10])
		}
	case "gba":
		if len(h) >= 0xc0 && h[0xb2] == 0x96 && code(h[0xac:0xb0]) {
			var check byte
			for _, v := range h[0xa0:0xbd] {
				check -= v
			}
			if check-0x19 == h[0xbd] {
				return "game_code", string(h[0xac:0xb0])
			}
		}
	case "gamecube", "wii":
		if len(h) >= 0x20 && code(h[:6]) &&
			((game.System == "gamecube" && string(h[0x1c:0x20]) == "\xc2\x33\x9f\x3d") ||
				(game.System == "wii" && string(h[0x18:0x1c]) == "\x5d\x1c\x9e\xa3")) {
			return "disc_id", string(h[:6])
		}
	}
	return "", ""
}

func crc16Native(data []byte) uint16 {
	crc := uint16(0xffff)
	for _, b := range data {
		crc ^= uint16(b)
		for range 8 {
			crc = (crc >> 1) ^ (0xa001 * (crc & 1))
		}
	}
	return crc
}

// Reuse a verified header ID while the source files are unchanged.
func matchingNativeID(old, current *Game) (string, string) {
	if old == nil || old.NativeID == "" || old.System != current.System || len(old.Files) != len(current.Files) {
		return "", ""
	}
	for i, file := range current.Files {
		if file.ID != old.Files[i].ID || file.Version != old.Files[i].Version {
			return "", ""
		}
	}
	return old.NativeIDType, old.NativeID
}
