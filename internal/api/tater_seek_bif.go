package api

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	taterSeekBIFFilenameSuffix = ".tater-preview.bif"
	taterSeekIntervalMS        = 10_000
	taterBIFHeaderSize         = 64
	taterBIFMaxFrames          = 10_000
	taterBIFMaxJPEG            = 1 << 20
)

var taterBIFMagic = [8]byte{0x89, 'B', 'I', 'F', 0x0d, 0x0a, 0x1a, 0x0a}

func taterSeekPreviewPath(mediaPath string) string {
	return mediaPath + taterSeekBIFFilenameSuffix
}

func writeTaterSeekBIF(ctx context.Context, output io.Writer, files []string) error {
	if len(files) == 0 || len(files) > taterBIFMaxFrames {
		return fmt.Errorf("invalid number of seek thumbnails: %d", len(files))
	}
	header := make([]byte, taterBIFHeaderSize+8*(len(files)+1))
	copy(header, taterBIFMagic[:])
	binary.LittleEndian.PutUint32(header[12:], uint32(len(files)))
	binary.LittleEndian.PutUint32(header[16:], taterSeekIntervalMS)
	offset := int64(len(header))
	sizes := make([]int64, len(files))
	for i, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		size := info.Size()
		if size < 4 || size > taterBIFMaxJPEG || offset+size > math.MaxUint32 {
			return fmt.Errorf("seek thumbnail or archive exceeds BIF size limits")
		}
		entry := header[taterBIFHeaderSize+i*8:]
		binary.LittleEndian.PutUint32(entry, uint32(i))
		binary.LittleEndian.PutUint32(entry[4:], uint32(offset))
		sizes[i] = size
		offset += size
	}
	end := header[len(header)-8:]
	binary.LittleEndian.PutUint32(end, math.MaxUint32)
	binary.LittleEndian.PutUint32(end[4:], uint32(offset))
	if _, err := output.Write(header); err != nil {
		return err
	}
	for i, path := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		image, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.CopyN(output, image, sizes[i])
		_ = image.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// The playback endpoint reads the small index and just one JPEG from the BIF.
func readTaterSeekBIFFrame(file io.ReaderAt, size, positionMS int64) ([]byte, int64, error) {
	var header [taterBIFHeaderSize]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return nil, 0, err
	}
	count := binary.LittleEndian.Uint32(header[12:])
	interval := binary.LittleEndian.Uint32(header[16:])
	if [8]byte(header[:8]) != taterBIFMagic || binary.LittleEndian.Uint32(header[8:]) != 0 ||
		count == 0 || count > taterBIFMaxFrames || interval != taterSeekIntervalMS {
		return nil, 0, fmt.Errorf("invalid Tater seek preview header")
	}
	index := make([]byte, 8*(count+1))
	if _, err := file.ReadAt(index, taterBIFHeaderSize); err != nil {
		return nil, 0, err
	}
	end := index[len(index)-8:]
	if binary.LittleEndian.Uint32(end) != math.MaxUint32 || int64(binary.LittleEndian.Uint32(end[4:])) != size {
		return nil, 0, fmt.Errorf("invalid Tater seek preview index")
	}
	frame := min(max(0, positionMS)/int64(interval), int64(count)-1)
	entry := index[frame*8:]
	start := int64(binary.LittleEndian.Uint32(entry[4:]))
	length := int64(binary.LittleEndian.Uint32(entry[12:])) - start
	if int64(binary.LittleEndian.Uint32(entry)) != frame || start < int64(taterBIFHeaderSize+len(index)) ||
		length < 4 || length > taterBIFMaxJPEG || start+length > size {
		return nil, 0, fmt.Errorf("invalid Tater seek thumbnail entry")
	}
	image := make([]byte, length)
	if _, err := file.ReadAt(image, start); err != nil {
		return nil, 0, err
	}
	if image[0] != 0xff || image[1] != 0xd8 || image[length-2] != 0xff || image[length-1] != 0xd9 {
		return nil, 0, fmt.Errorf("invalid Tater seek thumbnail JPEG")
	}
	return image, frame * int64(interval), nil
}
