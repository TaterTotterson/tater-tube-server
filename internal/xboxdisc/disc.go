// Package xboxdisc reads the game filesystem from original Xbox disc images.
package xboxdisc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

const (
	sectorSize   = 2048
	volumeSector = 32
	magic        = "MICROSOFT*XBOX*MEDIA"
	maxFiles     = 32768
	maxPath      = 180 // Leave room for the Xbox install directory on FATX.
	maxImageSize = 16 << 30
	ChunkSize    = 1 << 20
)

var ErrUnsupported = errors.New("unsupported or damaged Xbox disc image")

type Entry struct {
	Path         string
	Size         uint32
	Directory    bool
	imageOffset  int64
	bundleOffset int64
}

type Layout struct {
	entries []Entry
	data    []Entry
	bytes   int64
	cso     *csoIndex
}

// TitleID reads the game certificate from the disc's root executable.
// Certificate addresses are virtual addresses relative to the XBE base.
func (l *Layout) TitleID(source io.ReaderAt) (uint32, error) {
	if l.cso != nil {
		source = csoReader{source, l.cso}
	}
	for _, file := range l.entries {
		if !strings.EqualFold(file.Path, "default.xbe") || file.Directory {
			continue
		}
		const headerSize = 0x11c
		var header [headerSize]byte
		if file.Size < headerSize {
			return 0, ErrUnsupported
		}
		if _, err := source.ReadAt(header[:], file.imageOffset); err != nil {
			return 0, err
		}
		if string(header[:4]) != "XBEH" {
			return 0, ErrUnsupported
		}
		base := binary.LittleEndian.Uint32(header[0x104:])
		certificate := binary.LittleEndian.Uint32(header[0x118:])
		if certificate < base {
			return 0, ErrUnsupported
		}
		offset := uint64(certificate-base) + 8
		if offset+4 > uint64(file.Size) || offset > 1<<20 {
			return 0, ErrUnsupported
		}
		var title [4]byte
		if _, err := source.ReadAt(title[:], file.imageOffset+int64(offset)); err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint32(title[:]), nil
	}
	return 0, ErrUnsupported
}

func Parse(source io.ReaderAt, size int64) (*Layout, error) {
	if size < 24 || size > maxImageSize {
		return nil, ErrUnsupported
	}
	var prefix [4]byte
	if _, err := source.ReadAt(prefix[:], 0); err != nil {
		return nil, err
	}
	layout := &Layout{}
	if string(prefix[:]) == "CISO" {
		index, err := parseCSO(source, size)
		if err != nil {
			return nil, err
		}
		layout.cso = index
		source, size = csoReader{source, index}, index.size
	}
	var header [sectorSize]byte
	// XISO normally starts at byte zero. Full-disc dumps have a video
	// partition before the Xbox filesystem.
	for _, base := range []int64{0, 0x18300000, 0x0fd90000} {
		off := base + volumeSector*sectorSize
		if off+sectorSize > size {
			continue
		}
		if _, err := source.ReadAt(header[:], off); err != nil {
			return nil, err
		}
		if string(header[:20]) != magic || string(header[2028:]) != magic {
			continue
		}
		parser := directoryReader{
			source: source, base: base, end: size, layout: layout,
			names: make(map[string]bool), directories: make(map[int64]bool),
		}
		if err := parser.read("", binary.LittleEndian.Uint32(header[20:]), binary.LittleEndian.Uint32(header[24:]), 0); err != nil {
			return nil, err
		}
		if !parser.launchable {
			return nil, fmt.Errorf("%w: missing default.xbe", ErrUnsupported)
		}
		return layout, nil
	}
	return nil, ErrUnsupported
}

type directoryReader struct {
	source      io.ReaderAt
	base, end   int64
	layout      *Layout
	names       map[string]bool
	directories map[int64]bool
	launchable  bool
}

func fatxName(name string) bool {
	if len(name) == 0 || len(name) > 42 || name == "." || name == ".." ||
		strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, "\"*+,/:;<=>?\\[]|") {
		return false
	}
	for _, b := range []byte(name) {
		if b < 0x20 || b > 0x7e {
			return false
		}
	}
	return true
}

func (d *directoryReader) read(parent string, sector, size uint32, depth int) error {
	if size == 0 && sector == 0 && parent != "" {
		return nil
	}
	start := d.base + int64(sector)*sectorSize
	if depth >= 32 || size < 14 || size > 1<<20 || sector <= volumeSector ||
		start+int64(size) > d.end || d.directories[start] {
		return ErrUnsupported
	}
	d.directories[start] = true
	table := make([]byte, size)
	if _, err := d.source.ReadAt(table, start); err != nil {
		return err
	}
	queue := []int{0}
	visited := make(map[int]bool)
	for len(queue) != 0 {
		off := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if off+14 > len(table) || visited[off] || len(d.layout.entries) >= maxFiles || len(visited) >= 4096 {
			return ErrUnsupported
		}
		visited[off] = true
		entry := table[off:]
		if bytes.Count(entry[:14], []byte{0xff}) == 14 {
			continue
		}
		nameLen := int(entry[13])
		if nameLen > 42 || len(entry) < 14+nameLen {
			return ErrUnsupported
		}
		name := string(entry[14 : 14+nameLen])
		if !fatxName(name) {
			return fmt.Errorf("%w: %q is incompatible with FATX", ErrUnsupported, name)
		}
		rel := path.Join(parent, name)
		lower := strings.ToLower(rel)
		if len(rel) > maxPath || d.names[lower] {
			return fmt.Errorf("%w: invalid or duplicate game path", ErrUnsupported)
		}
		d.names[lower] = true
		sector := binary.LittleEndian.Uint32(entry[4:])
		size := binary.LittleEndian.Uint32(entry[8:])
		f := Entry{Path: rel, Directory: entry[12]&0x10 != 0}
		if f.Directory {
			d.layout.entries = append(d.layout.entries, f)
			if err := d.read(rel, sector, size, depth+1); err != nil {
				return err
			}
		} else {
			f.Size, f.imageOffset = size, d.base+int64(sector)*sectorSize
			if (size != 0 && (sector <= volumeSector || f.imageOffset+int64(size) > d.end)) ||
				d.layout.bytes+int64(size) > maxImageSize {
				return ErrUnsupported
			}
			if lower == "default.xbe" {
				var sig [4]byte
				if size < uint32(len(sig)) {
					return ErrUnsupported
				}
				if _, err := d.source.ReadAt(sig[:], f.imageOffset); err != nil {
					return err
				}
				if string(sig[:]) != "XBEH" {
					return ErrUnsupported
				}
				d.launchable = true
			}
			f.bundleOffset = d.layout.bytes
			d.layout.entries = append(d.layout.entries, f)
			if size > 0 {
				d.layout.data = append(d.layout.data, f)
				d.layout.bytes += int64(size)
			}
		}
		for _, child := range []uint16{binary.LittleEndian.Uint16(entry[2:]), binary.LittleEndian.Uint16(entry)} {
			if child != 0 && child != 0xffff {
				queue = append(queue, int(child)*4)
			}
		}
	}
	return nil
}

// Manifest sends the paths in transfer order. A directory has a size of zero
// and its kind is one. LE integers are independent of the host's word size.
func (l *Layout) Manifest() []byte {
	var out bytes.Buffer
	out.WriteString("TXI1")
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(l.entries)))
	_ = binary.Write(&out, binary.LittleEndian, uint64(l.bytes))
	for _, e := range l.entries {
		var kind byte
		if e.Directory {
			kind = 1
		}
		out.WriteByte(kind)
		out.WriteByte(byte(len(e.Path)))
		_ = binary.Write(&out, binary.LittleEndian, e.Size)
		out.WriteString(e.Path)
	}
	return out.Bytes()
}

// Chunk reads one bounded, resumable window of the concatenated game files.
// It never includes disc padding, directory tables or the video partition.
func (l *Layout) Chunk(source io.ReaderAt, offset int64) ([]byte, error) {
	if offset < 0 || offset >= l.bytes {
		return nil, io.EOF
	}
	out := make([]byte, min(int64(ChunkSize), l.bytes-offset))
	if _, err := l.ReadChunk(source, offset, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *Layout) Size() int64 { return l.bytes }

// ReadChunk fills a reusable transfer buffer with at most one chunk.
func (l *Layout) ReadChunk(source io.ReaderAt, offset int64, out []byte) (int, error) {
	if offset < 0 || offset >= l.bytes {
		return 0, io.EOF
	}
	if l.cso != nil {
		source = csoReader{source, l.cso}
	}
	out = out[:min(int64(ChunkSize), int64(len(out)), l.bytes-offset)]
	start := sort.Search(len(l.data), func(i int) bool {
		f := l.data[i]
		return f.bundleOffset+int64(f.Size) > offset
	})
	for pos := 0; pos < len(out); start++ {
		f := l.data[start]
		skip := offset - f.bundleOffset
		n := min(int(int64(f.Size)-skip), len(out)-pos)
		if _, err := source.ReadAt(out[pos:pos+n], f.imageOffset+skip); err != nil {
			return 0, err
		}
		offset += int64(n)
		pos += n
	}
	return len(out), nil
}
