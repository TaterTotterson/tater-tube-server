package xboxdisc

import (
	"encoding/binary"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/pierrec/lz4/v4"
)

const MaxCCIParts = 16

// CCIName returns the disc stem (including its folder) and the part number.
// An unnumbered CCI has part zero.
func CCIName(name string) (string, int) {
	stem := strings.TrimSuffix(name, path.Ext(name))
	tail := path.Ext(stem)
	if len(tail) <= 1 || strings.Trim(tail[1:], "0123456789") != "" {
		return stem, 0
	}
	part, err := strconv.Atoi(tail[1:])
	if err != nil || part < 1 || part > MaxCCIParts {
		part = MaxCCIParts + 1
	}
	return strings.TrimSuffix(stem, tail), part
}

type cciPart struct {
	end     int64
	entries []uint32
}

// CCIIndex is immutable. Install requests with the same disc version can
// share it while opening their own descriptors for the physical parts.
type CCIIndex struct {
	parts []cciPart
	size  int64
}

// IndexCCI accepts ordered Repackinator CCI v1 parts. Every part stores its
// own sector index and the decoded size of that part.
func IndexCCI(sources []io.ReaderAt, lengths []int64) (*CCIIndex, error) {
	if len(sources) != len(lengths) || len(sources) == 0 || len(sources) > MaxCCIParts {
		return nil, ErrUnsupported
	}
	index := &CCIIndex{}
	for i, src := range sources {
		part, err := readCCIIndex(src, lengths[i], maxImageSize-index.size)
		if err != nil {
			return nil, err
		}
		index.size += part.end
		part.end = index.size
		index.parts = append(index.parts, part)
	}
	return index, nil
}

func readCCIIndex(src io.ReaderAt, length, remaining int64) (cciPart, error) {
	const headerSize = 32
	var header [headerSize]byte
	if length < headerSize {
		return cciPart{}, ErrUnsupported
	}
	if _, err := src.ReadAt(header[:], 0); err != nil {
		return cciPart{}, err
	}
	size := binary.LittleEndian.Uint64(header[8:])
	table := binary.LittleEndian.Uint64(header[16:])
	if string(header[:4]) != "CCIM" || binary.LittleEndian.Uint32(header[4:]) != headerSize ||
		binary.LittleEndian.Uint32(header[24:]) != sectorSize || binary.LittleEndian.Uint32(header[28:]) != 0x0201 ||
		size == 0 || size > uint64(remaining) || size%sectorSize != 0 ||
		table < headerSize || table > uint64(length) || table > (1<<31-1)*4 {
		return cciPart{}, ErrUnsupported
	}
	count := int(size / sectorSize)
	if uint64(count+1)*4 > uint64(length)-table {
		return cciPart{}, ErrUnsupported
	}
	entries := make([]uint32, count+1)
	if err := binary.Read(io.NewSectionReader(src, int64(table), int64(len(entries))*4), binary.LittleEndian, entries); err != nil {
		return cciPart{}, err
	}
	if indexedSectorOffset(entries[0]) != headerSize || indexedSectorOffset(entries[count]) != int64(table) {
		return cciPart{}, ErrUnsupported
	}
	for i, entry := range entries[:count] {
		span := indexedSectorOffset(entries[i+1]) - indexedSectorOffset(entry)
		if (entry>>31 == 0 && span != sectorSize) || span < 4 || span > sectorSize {
			return cciPart{}, ErrUnsupported
		}
	}
	return cciPart{end: int64(size), entries: entries}, nil
}

// Image binds the index to open descriptors for the same version of the disc.
func (c *CCIIndex) Image(sources []io.ReaderAt) *io.SectionReader {
	return io.NewSectionReader(cciReader{c, sources}, 0, c.size)
}

type cciReader struct {
	index   *CCIIndex
	sources []io.ReaderAt
}

func (r cciReader) ReadAt(dst []byte, off int64) (int, error) {
	var copied int
	for len(dst) > 0 && off >= 0 && off < r.index.size {
		i := sort.Search(len(r.index.parts), func(i int) bool { return r.index.parts[i].end > off })
		part := r.index.parts[i]
		start := int64(0)
		if i > 0 {
			start = r.index.parts[i-1].end
		}
		n := int(min(int64(len(dst)), part.end-off, ChunkSize))
		read, err := part.readAt(r.sources[i], dst[:n], off-start)
		copied += read
		if err != nil {
			return copied, err
		}
		off += int64(n)
		dst = dst[n:]
	}
	if len(dst) > 0 {
		return copied, io.EOF
	}
	return copied, nil
}

func (p cciPart) readAt(src io.ReaderAt, dst []byte, off int64) (int, error) {
	end := off + int64(len(dst))
	first, last := int(off/sectorSize), int((end-1)/sectorSize)
	begin := indexedSectorOffset(p.entries[first])
	blocks := make([]byte, indexedSectorOffset(p.entries[last+1])-begin)
	if _, err := src.ReadAt(blocks, begin); err != nil {
		return 0, err
	}
	var decoded [sectorSize]byte
	var copied int
	for i := first; i <= last; i++ {
		entry := p.entries[i]
		block := blocks[indexedSectorOffset(entry)-begin : indexedSectorOffset(p.entries[i+1])-begin]
		if entry>>31 != 0 {
			pad := int(block[0])
			if pad > 3 || len(block) <= 1+pad {
				return copied, ErrUnsupported
			}
			n, err := lz4.UncompressBlock(block[1:len(block)-pad], decoded[:])
			if err != nil || n != sectorSize {
				return copied, ErrUnsupported
			}
			block = decoded[:]
		}
		lo := max(0, off-int64(i)*sectorSize)
		hi := min(sectorSize, end-int64(i)*sectorSize)
		copied += copy(dst[copied:], block[lo:hi])
	}
	return copied, nil
}
