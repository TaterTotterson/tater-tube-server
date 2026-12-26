package xboxdisc

import (
	"encoding/binary"
	"io"

	"github.com/pierrec/lz4/v4"
)

type csoIndex struct {
	size    int64
	entries []uint32
}

func indexedSectorOffset(entry uint32) int64 {
	return int64(entry&0x7fffffff) * 4
}

func parseCSO(src io.ReaderAt, length int64) (*csoIndex, error) {
	var header [24]byte
	if _, err := src.ReadAt(header[:], 0); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint64(header[8:])
	if binary.LittleEndian.Uint32(header[4:]) != 24 ||
		binary.LittleEndian.Uint32(header[16:]) != sectorSize ||
		binary.LittleEndian.Uint32(header[20:]) != 0x0202 ||
		size < 34*sectorSize || size > maxImageSize || size%sectorSize != 0 {
		return nil, ErrUnsupported
	}
	count := int(size / sectorSize)
	tableEnd := int64(24 + 4*(count+1))
	if tableEnd > length {
		return nil, ErrUnsupported
	}
	buf := make([]byte, 4*(count+1))
	if _, err := src.ReadAt(buf, 24); err != nil {
		return nil, err
	}
	entries := make([]uint32, count+1)
	for i := range entries {
		entries[i] = binary.LittleEndian.Uint32(buf[i*4:])
		if i > 0 {
			block := indexedSectorOffset(entries[i]) - indexedSectorOffset(entries[i-1])
			if block < 4 || block > sectorSize {
				return nil, ErrUnsupported
			}
		}
	}
	end := indexedSectorOffset(entries[count])
	if indexedSectorOffset(entries[0]) != tableEnd || end > length || length-end > 1027 || entries[count]>>31 != 0 {
		return nil, ErrUnsupported
	}
	return &csoIndex{size: int64(size), entries: entries}, nil
}

type csoReader struct {
	src   io.ReaderAt
	index *csoIndex
}

func (r csoReader) ReadAt(out []byte, offset int64) (int, error) {
	if offset < 0 || offset >= r.index.size {
		return 0, io.EOF
	}
	end := min(offset+int64(len(out)), r.index.size)
	if end == offset {
		return 0, nil
	}
	first, last := int(offset/sectorSize), int((end-1)/sectorSize)
	begin := indexedSectorOffset(r.index.entries[first])
	compressed := make([]byte, indexedSectorOffset(r.index.entries[last+1])-begin)
	if _, err := r.src.ReadAt(compressed, begin); err != nil {
		return 0, err
	}
	var sector [sectorSize]byte
	var copied int
	for i := first; i <= last; i++ {
		a := r.index.entries[i]
		block := compressed[indexedSectorOffset(a)-begin : indexedSectorOffset(r.index.entries[i+1])-begin]
		if a>>31 != 0 {
			n := int(binary.LittleEndian.Uint32(block))
			if n <= 0 || n > len(block)-4 || len(block)-4-n > 3 {
				return copied, ErrUnsupported
			}
			written, err := lz4.UncompressBlock(block[4:4+n], sector[:])
			if err != nil || written != sectorSize {
				return copied, ErrUnsupported
			}
			block = sector[:]
		} else if len(block) != sectorSize {
			return copied, ErrUnsupported
		}
		low := max(offset-int64(i)*sectorSize, 0)
		high := min(end-int64(i)*sectorSize, sectorSize)
		copied += copy(out[copied:], block[low:high])
	}
	if copied < len(out) {
		return copied, io.EOF
	}
	return copied, nil
}
