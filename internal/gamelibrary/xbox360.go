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

type xboxPackage struct {
	parts uint32
	bytes uint64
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
	var pkg xboxPackage
	if fi.Size() < 0xad0e {
		return pkg, false
	}
	f, err := root.Open(rel)
	if err != nil {
		return pkg, false
	}
	defer f.Close()
	var header [0x3a9]byte
	if _, err = io.ReadFull(f, header[:]); err != nil || string(header[:4]) != "LIVE" ||
		binary.BigEndian.Uint32(header[0x340:]) != 0xad0e {
		return pkg, false
	}
	kind := binary.BigEndian.Uint32(header[0x344:])
	if strings.EqualFold(path.Base(path.Dir(rel)), "000D0000") {
		return pkg, kind == 0xd0000
	}
	pkg.parts = binary.BigEndian.Uint32(header[0x39d:])
	pkg.bytes = binary.BigEndian.Uint64(header[0x3a1:])
	return pkg, kind == 0x7000 && pkg.parts > 0 && pkg.parts < 512 && pkg.bytes > 0
}

func (p xboxPackage) files(rel string, info map[string]fs.FileInfo) []string {
	files := []string{rel}
	remaining := p.bytes
	for i := range p.parts {
		part := fmt.Sprintf("%s.data/Data%04d", rel, i)
		fi := info[part]
		if fi == nil || fi.Size() <= 0 || uint64(fi.Size()) > remaining {
			return nil
		}
		remaining -= uint64(fi.Size())
		files = append(files, part)
	}
	if remaining != 0 {
		return nil
	}
	return files
}

func xboxPackageTitle(rel string) string {
	// RetroNAS stores the readable title above the content type directory.
	title := path.Base(path.Dir(path.Dir(rel)))
	if title == "." || lookup(title) != nil {
		return ""
	}
	return strings.TrimSpace(tags.ReplaceAllString(title, ""))
}
