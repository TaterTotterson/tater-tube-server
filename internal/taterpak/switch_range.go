package taterpak

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"io/fs"
	"sort"
)

const switchSectionSize = 64

type switchSection struct {
	offset, end, relative uint64
	key                   [16]byte
	nonce                 [8]byte
}

// The SWP1 map is stored in the archive index and validated again by the
// native parser. Each section uses AES-CTR with an absolute NCA byte position.
func parseSwitchSections(data []byte, size int64) ([]switchSection, error) {
	if len(data) < 8 || string(data[:4]) != "SWP1" || size < 0 {
		return nil, fs.ErrInvalid
	}
	count := uint64(binary.LittleEndian.Uint32(data[4:8]))
	if count == 0 || count > 65535 || uint64(len(data)) != 8+count*switchSectionSize {
		return nil, fs.ErrInvalid
	}
	sections := make([]switchSection, count)
	var previous uint64
	for i := range sections {
		p := data[8+i*switchSectionSize:]
		offset := binary.LittleEndian.Uint64(p)
		length := binary.LittleEndian.Uint64(p[8:])
		relative := binary.LittleEndian.Uint64(p[16:])
		kind := binary.LittleEndian.Uint64(p[24:])
		if length == 0 || offset < previous || offset > uint64(size) ||
			length > uint64(size)-offset || relative > ^uint64(0)-length ||
			(kind != 3 && kind != 4) {
			return nil, fs.ErrInvalid
		}
		section := &sections[i]
		section.offset, section.end, section.relative = offset, offset+length, relative
		copy(section.key[:], p[32:48])
		copy(section.nonce[:], p[48:56])
		previous = section.end
	}
	return sections, nil
}

// Re-encrypt only the requested plaintext window. CTR permits seeking to any
// byte; unchanged bytes outside mapped NCA sections remain untouched.
func encryptSwitchWindow(data []byte, start int64, sections []switchSection) error {
	if len(sections) == 0 {
		return nil
	}
	if start < 0 || uint64(start) > ^uint64(0)-uint64(len(data)) {
		return fs.ErrInvalid
	}
	begin, end := uint64(start), uint64(start)+uint64(len(data))
	first := sort.Search(len(sections), func(i int) bool { return sections[i].end > begin })
	for _, section := range sections[first:] {
		if section.offset >= end {
			break
		}
		lo, hi := max(begin, section.offset), min(end, section.end)
		position := section.relative + lo - section.offset
		block, err := aes.NewCipher(section.key[:])
		if err != nil {
			return err
		}
		var counter [16]byte
		copy(counter[:8], section.nonce[:])
		binary.BigEndian.PutUint64(counter[8:], position>>4)
		stream := cipher.NewCTR(block, counter[:])
		if skip := position & 15; skip != 0 {
			var prefix [16]byte
			stream.XORKeyStream(prefix[:skip], prefix[:skip])
		}
		part := data[lo-begin : hi-begin]
		stream.XORKeyStream(part, part)
	}
	return nil
}
