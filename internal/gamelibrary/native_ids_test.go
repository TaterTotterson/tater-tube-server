package gamelibrary

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLooseNativeIDsAndCoverProviders(t *testing.T) {
	root := t.TempDir()
	threeDS := make([]byte, 0x200)
	copy(threeDS[0x100:], "NCSD")
	binary.LittleEndian.PutUint64(threeDS[0x108:], 0x0004000000030700)
	fixture(t, root, "3DS/Abbreviated.3ds", string(threeDS))

	cia := make([]byte, 0x2400)
	binary.LittleEndian.PutUint32(cia, 0x2020)
	binary.LittleEndian.PutUint32(cia[0x10:], 0x204)
	binary.BigEndian.PutUint32(cia[0x2040:], 0x10004)
	binary.BigEndian.PutUint64(cia[0x2040+0x140+0x4c:], 0x0004000000030701)
	fixture(t, root, "3DS/Other.cia", string(cia))

	ds := make([]byte, 0x200)
	copy(ds[0x0c:], "ABCE")
	binary.LittleEndian.PutUint16(ds[0x15c:], crc16Native(ds[0xc0:0x15c]))
	binary.LittleEndian.PutUint16(ds[0x15e:], crc16Native(ds[:0x15e]))
	fixture(t, root, "DS/Short.nds", string(ds))

	gba := make([]byte, 0xc0)
	copy(gba[0xac:], "ABCE")
	gba[0xb2] = 0x96
	for _, value := range gba[0xa0:0xbd] {
		gba[0xbd] -= value
	}
	gba[0xbd] -= 0x19
	fixture(t, root, "GBA/Short.gba", string(gba))

	cube := make([]byte, 0x40)
	copy(cube, "ABCE01")
	copy(cube[0x1c:], []byte{0xc2, 0x33, 0x9f, 0x3d})
	fixture(t, root, "GameCube/Short.gcm", string(cube))
	wii := make([]byte, 0x40)
	copy(wii, "ABCJ01")
	copy(wii[0x18:], []byte{0x5d, 0x1c, 0x9e, 0xa3})
	fixture(t, root, "Wii/Short.iso", string(wii))
	// A disc shaped filename without a valid header must retain name matching.
	fixture(t, root, "Wii/Unknown.iso", "invalid")

	idx, err := Scan(Settings{Root: root, OnlineCovers: true})
	require.NoError(t, err)
	want := map[string][3]string{
		"3DS/Abbreviated.3ds": {"title_id", "0004000000030700", "https://api.nlib.cc/ctr/0004000000030700/icon"},
		"3DS/Other.cia":       {"title_id", "0004000000030701", "https://api.nlib.cc/ctr/0004000000030701/icon"},
		"DS/Short.nds":        {"game_code", "ABCE", "libretro-thumbnails"},
		"GBA/Short.gba":       {"game_code", "ABCE", "libretro-thumbnails"},
		"GameCube/Short.gcm":  {"disc_id", "ABCE01", "https://art.gametdb.com/wii/cover/US/ABCE01.png"},
		"Wii/Short.iso":       {"disc_id", "ABCJ01", "https://art.gametdb.com/wii/cover/JA/ABCJ01.png"},
		"Wii/Unknown.iso":     {"", "", "libretro-thumbnails"},
	}
	require.Len(t, idx.Catalog.Games, len(want))
	for _, game := range idx.Catalog.Games {
		rel := idx.files[game.Files[0].ID].rel
		expected, ok := want[rel]
		require.True(t, ok, rel)
		require.Equal(t, expected[0], game.NativeIDType, rel)
		require.Equal(t, expected[1], game.NativeID, rel)
		packed := packMetadata(game)
		require.Equal(t, game.NativeIDType, packed.NativeIDType, rel)
		require.Equal(t, game.NativeID, packed.NativeID, rel)
		id, _, _ := strings.Cut(game.Art, "-")
		src := idx.covers[id]
		require.Contains(t, src.endpoint, expected[2], rel)
		if game.System == "gamecube" || (game.System == "wii" && game.NativeID != "") || game.System == "3ds" {
			require.Contains(t, src.fallback, "libretro-thumbnails", rel)
		}
	}
}

func TestNativeCoverFallsBackAndRestoresFromSnapshot(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	image := make([]byte, 0x40)
	copy(image, "ABCE01")
	copy(image[0x1c:], []byte{0xc2, 0x33, 0x9f, 0x3d})
	fixture(t, root, "GameCube/Short.gcm", string(image))
	cfg := Settings{Root: root, OnlineCovers: true}
	idx, err := Scan(cfg)
	require.NoError(t, err)
	require.NoError(t, idx.readRecords(t.Context(), data, nil, nil))
	idx.saveCatalog(data, idx.prepareCatalog())
	restored := loadCatalog(data, cfg)
	require.NotNil(t, restored)
	require.Equal(t, idx.covers, restored.covers)
	game := restored.Catalog.Games[0]
	id, _, _ := strings.Cut(game.Art, "-")
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	calls := 0
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host == "art.gametdb.com" {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		require.Equal(t, "raw.githubusercontent.com", req.URL.Host)
		return coverResponse(testPNG(t)), nil
	})}
	cover, _, err := restored.Cover(context.Background(), data, id)
	require.NoError(t, err)
	got, err := io.ReadAll(cover)
	require.NoError(t, err)
	require.NoError(t, cover.Close())
	require.True(t, bytes.Equal(testPNG(t), got))
	require.Equal(t, 2, calls)
}

func TestThreeDSNativeIconIsDeliveredAsPNG(t *testing.T) {
	idx := &Index{covers: map[string]coverSource{}}
	game := Game{System: "3ds", Title: "Short", NativeIDType: "title_id", NativeID: "0004000000030700"}
	idx.onlineCover(&game, "3DS", "3DS/Short.3ds")
	id, _, _ := strings.Cut(game.Art, "-")
	require.Equal(t, threeDSCoverVersion, idx.covers[id].version)
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "api.nlib.cc", req.URL.Host)
		return coverResponse(encoded.Bytes()), nil
	})}
	cover, _, err := idx.Cover(t.Context(), t.TempDir(), id)
	require.NoError(t, err)
	defer cover.Close()
	_, err = png.Decode(cover)
	require.NoError(t, err)
}
