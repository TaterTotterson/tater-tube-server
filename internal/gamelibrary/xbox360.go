package gamelibrary

import (
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
)

// Only game content directories are eligible. Other Xbox 360 directories
// contain similarly named updates, add-ons, profiles and save data.
var xboxPackageName = regexp.MustCompile(`^[0-9a-fA-F]{8,64}$`)
var xboxPartName = regexp.MustCompile(`^Data[0-9]{4}$`)

const xboxContentFormat = "xbox360-content"

func xboxExecutable(root *os.Root, rel string) bool {
	f, err := root.Open(rel)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && (string(magic[:]) == "XEX2" || string(magic[:]) == "XEX1")
}

func xboxPackagePath(rel string) bool {
	switch strings.ToUpper(path.Base(path.Dir(rel))) {
	case "000D0000", "00007000":
		return xboxPackageName.MatchString(path.Base(rel))
	}
	return false
}

func xboxPackagePart(rel string) bool {
	dir := path.Dir(rel)
	return strings.HasSuffix(dir, ".data") && xboxPartName.MatchString(path.Base(rel)) &&
		xboxPackagePath(strings.TrimSuffix(dir, ".data"))
}

type xboxPackage struct {
	titleID uint32
	parts   uint32
	bytes   uint64
}

func (d *directory) indexXboxPackage(root *os.Root, rel string, fi fs.FileInfo) {
	pkg, ok := readXboxPackage(root, rel, fi)
	if !ok {
		return
	}
	if d.packages == nil {
		d.packages = map[string]xboxPackage{}
	}
	d.packages[rel] = pkg
}

// Read only the public package header. The file and all its data parts
// remain unmodified and retain their original relative paths.
func readXboxPackage(root *os.Root, rel string, fi fs.FileInfo) (xboxPackage, bool) {
	f, err := root.Open(rel)
	if err != nil {
		return xboxPackage{}, false
	}
	defer f.Close()
	return parseXboxPackage(f, rel, fi.Size())
}

func parseXboxPackage(f io.Reader, rel string, size int64) (xboxPackage, bool) {
	var pkg xboxPackage
	if size < 0xad0e {
		return pkg, false
	}
	var header [0x3a9]byte
	if _, err := io.ReadFull(f, header[:]); err != nil || string(header[:4]) != "LIVE" ||
		binary.BigEndian.Uint32(header[0x340:]) != 0xad0e {
		return pkg, false
	}
	kind := binary.BigEndian.Uint32(header[0x344:])
	pkg.titleID = binary.BigEndian.Uint32(header[0x360:])
	if strings.EqualFold(path.Base(path.Dir(rel)), "000D0000") {
		return pkg, kind == 0xd0000
	}
	pkg.parts = binary.BigEndian.Uint32(header[0x39d:])
	pkg.bytes = binary.BigEndian.Uint64(header[0x3a1:])
	return pkg, kind == 0x7000 && pkg.parts > 0 && pkg.parts < 512 && pkg.bytes > 0
}

func (p xboxPackage) files(rel string, size func(string) int64) []string {
	files := []string{rel}
	remaining := p.bytes
	for i := range p.parts {
		part := fmt.Sprintf("%s.data/Data%04d", rel, i)
		bytes := size(part)
		if bytes <= 0 || uint64(bytes) > remaining {
			return nil
		}
		remaining -= uint64(bytes)
		files = append(files, part)
	}
	if remaining != 0 {
		return nil
	}
	return files
}

// Xbox360GoD exposes only complete, indexed GoD package sets. The FATX limit
// allows at most 37 characters before the .data suffix.
func (idx *Index) Xbox360GoD(id string) []File {
	g := idx.games[id]
	if g == nil || g.System != "xbox360" || len(g.Files) < 2 || len(g.Files) > 512 {
		return nil
	}
	header := idx.files[g.Files[0].ID]
	name := path.Base(header.rel)
	if header.root != idx.Settings.Root || !strings.EqualFold(path.Base(path.Dir(header.rel)), "00007000") ||
		!xboxPackageName.MatchString(name) || len(name) > 37 || g.Files[0].Name != name ||
		g.Files[0].Size < 0xad0e || g.Files[0].Size > 1<<20 {
		return nil
	}
	for i, file := range g.Files[1:] {
		part := fmt.Sprintf("%s.data/Data%04d", name, i)
		e := idx.files[file.ID]
		if file.Name != part || e.root != header.root || e.rel != path.Join(path.Dir(header.rel), part) ||
			file.Size <= 0 || file.Size > 1<<30 {
			return nil
		}
	}
	return g.Files
}

// Xbox360Arcade exposes one complete Arcade STFS package. The scan already
// checked its header; these path and size checks prevent an unrelated library
// file from being offered as console-installable content.
func (idx *Index) Xbox360Arcade(id string) []File {
	g := idx.games[id]
	if g == nil || g.System != "xbox360" || g.XboxTitleID == 0 || len(g.Files) != 1 {
		return nil
	}
	file := g.Files[0]
	header := idx.files[file.ID]
	name := path.Base(header.rel)
	if header.root != idx.Settings.Root || !strings.EqualFold(path.Base(path.Dir(header.rel)), "000D0000") ||
		!xboxPackageName.MatchString(name) || len(name) > 42 || file.Name != name ||
		file.Size < 0xad0e || file.Size > int64(^uint32(0)) {
		return nil
	}
	return g.Files
}

func xboxPackageTitle(rel string) string {
	// RetroNAS stores the readable title above the content type directory.
	title := path.Base(path.Dir(path.Dir(rel)))
	if title == "." || lookup(title) != nil {
		return ""
	}
	return strings.TrimSpace(tags.ReplaceAllString(title, ""))
}
