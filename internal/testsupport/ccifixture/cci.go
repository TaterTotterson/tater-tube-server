// Package ccifixture creates synthetic Xbox CCI containers for integration tests.
package ccifixture

import (
	"encoding/binary"

	"github.com/pierrec/lz4/v4"
)

const SectorSize = 2048

// Encode wraps a whole number of disc sectors as a standalone CCI part.
// Compressible sectors are encoded with LZ4 and other sectors are kept raw.
func Encode(iso []byte) []byte {
	if len(iso)%SectorSize != 0 {
		panic("CCI fixture must contain whole sectors")
	}
	out := make([]byte, 32)
	copy(out, "CCIM")
	binary.LittleEndian.PutUint32(out[4:], 32)
	binary.LittleEndian.PutUint64(out[8:], uint64(len(iso)))
	binary.LittleEndian.PutUint32(out[24:], SectorSize)
	out[28], out[29] = 1, 2

	var index []uint32
	scratch := make([]byte, lz4.CompressBlockBound(SectorSize))
	var compressor lz4.Compressor
	for off := 0; off < len(iso); off += SectorSize {
		pos := uint32(len(out) / 4)
		sector := iso[off : off+SectorSize]
		n, err := compressor.CompressBlock(sector, scratch)
		if err != nil {
			panic(err)
		}
		if n > 0 && n < SectorSize-8 {
			pad := -(1 + n) & 3
			out = append(out, byte(pad))
			out = append(out, scratch[:n]...)
			out = append(out, make([]byte, pad)...)
			pos |= 1 << 31
		} else {
			out = append(out, sector...)
		}
		index = append(index, pos)
	}
	binary.LittleEndian.PutUint64(out[16:], uint64(len(out)))
	index = append(index, uint32(len(out)/4))
	for _, pos := range index {
		out = binary.LittleEndian.AppendUint32(out, pos)
	}
	return out
}
