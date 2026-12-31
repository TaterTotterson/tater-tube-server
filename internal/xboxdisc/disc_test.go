package xboxdisc

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/pierrec/lz4/v4"
	"github.com/stretchr/testify/require"
)

func testEntry(out []byte, left, right uint16, sector, size uint32, directory bool, name string) {
	binary.LittleEndian.PutUint16(out, left)
	binary.LittleEndian.PutUint16(out[2:], right)
	binary.LittleEndian.PutUint32(out[4:], sector)
	binary.LittleEndian.PutUint32(out[8:], size)
	out[12] = 0
	if directory {
		out[12] = 0x10
	}
	out[13] = byte(len(name))
	copy(out[14:], name)
}

func testDisc() []byte {
	img := make([]byte, 40*sectorSize)
	head := img[32*sectorSize:]
	copy(head, magic)
	copy(head[2028:], magic)
	binary.LittleEndian.PutUint32(head[20:], 33)
	binary.LittleEndian.PutUint32(head[24:], 80)
	root := img[33*sectorSize:]
	testEntry(root, 8, 14, 34, 6, false, "default.xbe")
	testEntry(root[32:], 0xffff, 0, 35, 32, true, "Data")
	testEntry(root[56:], 0, 0, 37, 32, true, "Empty")
	testEntry(img[35*sectorSize:], 0, 0, 36, 4, false, "game.bin")
	copy(img[34*sectorSize:], "XBEH42")
	copy(img[36*sectorSize:], "data")
	copy(img[37*sectorSize:], bytes.Repeat([]byte{0xff}, 32))
	return img
}

func testCSO(t *testing.T, img []byte) []byte {
	t.Helper()
	sectors := len(img) / sectorSize
	cso := make([]byte, 24+4*(sectors+1))
	copy(cso, "CISO")
	binary.LittleEndian.PutUint32(cso[4:], 24)
	binary.LittleEndian.PutUint64(cso[8:], uint64(len(img)))
	binary.LittleEndian.PutUint32(cso[16:], sectorSize)
	binary.LittleEndian.PutUint32(cso[20:], 0x0202)
	for i := 0; i < sectors; i++ {
		sector := img[i*sectorSize : (i+1)*sectorSize]
		entry := uint32(len(cso) / 4)
		if i == 34 {
			cso = append(cso, sector...)
		} else {
			block := make([]byte, lz4.CompressBlockBound(sectorSize))
			n, err := lz4.CompressBlock(sector, block, nil)
			require.NoError(t, err)
			require.Positive(t, n)
			entry |= 1 << 31
			cso = binary.LittleEndian.AppendUint32(cso, uint32(n))
			cso = append(cso, block[:n]...)
			cso = append(cso, make([]byte, (4-n%4)%4)...)
		}
		binary.LittleEndian.PutUint32(cso[24+i*4:], entry)
	}
	binary.LittleEndian.PutUint32(cso[24+sectors*4:], uint32(len(cso)/4))
	return cso
}

func TestDiscManifestAndResume(t *testing.T) {
	img := testDisc()
	var manifest []byte
	for _, data := range [][]byte{img, testCSO(t, img)} {
		source := bytes.NewReader(data)
		layout, err := Parse(source, source.Size())
		require.NoError(t, err)
		require.Len(t, layout.entries, 4)
		require.Equal(t, "Data/game.bin", layout.entries[2].Path)
		require.True(t, layout.entries[3].Directory)
		if manifest == nil {
			manifest = layout.Manifest()
		} else {
			require.Equal(t, manifest, layout.Manifest())
		}
		out, err := layout.Chunk(source, 2)
		require.NoError(t, err)
		require.Equal(t, "EH42data", string(out))
		_, err = layout.Chunk(source, 10)
		require.Error(t, err)
	}
}

func TestDiscTitleIDFromCertificate(t *testing.T) {
	img := testDisc()
	// The certificate address is virtual; its title ID sits eight bytes in.
	testEntry(img[33*sectorSize:], 8, 14, 34, 0x200, false, "default.xbe")
	xbe := img[34*sectorSize:]
	binary.LittleEndian.PutUint32(xbe[0x104:], 0x10000)
	binary.LittleEndian.PutUint32(xbe[0x118:], 0x10180)
	binary.LittleEndian.PutUint32(xbe[0x188:], 0x4D530021)
	for _, data := range [][]byte{img, testCSO(t, img)} {
		source := bytes.NewReader(data)
		layout, err := Parse(source, source.Size())
		require.NoError(t, err)
		id, err := layout.TitleID(source)
		require.NoError(t, err)
		require.Equal(t, uint32(0x4D530021), id)
	}
	binary.LittleEndian.PutUint32(xbe[0x118:], 0xFFFFFFFF)
	layout, err := Parse(bytes.NewReader(img), int64(len(img)))
	require.NoError(t, err)
	_, err = layout.TitleID(bytes.NewReader(img))
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestDiscRejectsInvalidDirectory(t *testing.T) {
	img := testDisc()
	testEntry(img[35*sectorSize:], 0, 0, 36, 4, false, "..")
	_, err := Parse(bytes.NewReader(img), int64(len(img)))
	require.ErrorIs(t, err, ErrUnsupported)

	img = testDisc()
	binary.LittleEndian.PutUint16(img[33*sectorSize+32:], 8)
	_, err = Parse(bytes.NewReader(img), int64(len(img)))
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestDiscBundleOffsetBeyondFourGiB(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "disc-")
	require.NoError(t, err)
	defer f.Close()
	const first = uint32(48)
	const second = first + (3<<30)/sectorSize
	const third = second + (1<<30)/sectorSize
	img := testDisc()
	root := img[33*sectorSize:]
	// Three records after the executable, traversed in bundle order.
	testEntry(root, 8, 0, 34, 6, false, "default.xbe")
	testEntry(root[32:], 14, 0, first, 3<<30, false, "large.bin")
	testEntry(root[56:], 20, 0, second, 1<<30, false, "more.bin")
	testEntry(root[80:], 0, 0, third, 4, false, "end")
	binary.LittleEndian.PutUint32(img[32*sectorSize+24:], 100)
	_, err = f.Write(img)
	require.NoError(t, err)
	_, err = f.WriteAt([]byte("tail"), int64(third)*sectorSize)
	require.NoError(t, err)
	stat, err := f.Stat()
	require.NoError(t, err)
	layout, err := Parse(f, stat.Size())
	require.NoError(t, err)
	out, err := layout.Chunk(f, (1<<32)+6)
	require.NoError(t, err)
	require.Equal(t, "tail", string(out))
}
