package gamelibrary

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/stretchr/testify/require"
)

func TestXbox360CoverFallbackAndOfflineSave(t *testing.T) {
	for _, packed := range []bool{false, true} {
		name := "raw"
		if packed {
			name = "tpak"
		}
		t.Run(name, func(t *testing.T) {
			if packed && !taterpak.Available() {
				t.Skip("build taterpak-worker for packed cover tests")
			}
			root, storage := t.TempDir(), t.TempDir()
			const gamePath = "Xbox 360/Sample [DEADBEEF]/00007000/ABCDEF01"
			header := make([]byte, 0xb000)
			copy(header, "LIVE")
			binary.BigEndian.PutUint32(header[0x340:], 0xad0e)
			binary.BigEndian.PutUint32(header[0x344:], 0x7000)
			binary.BigEndian.PutUint32(header[0x360:], 0x4d5309c9)
			binary.BigEndian.PutUint32(header[0x39d:], 1)
			binary.BigEndian.PutUint64(header[0x3a1:], 4)
			fixture(t, root, gamePath, string(header))
			fixture(t, root, gamePath+".data/Data0000", "part")
			if packed {
				out, err := os.OpenRoot(root)
				require.NoError(t, err)
				defer out.Close()
				_, _, err = taterpak.Pack(t.Context(), root, []string{gamePath}, out, taterpak.Options{Mode: "fast"})
				require.NoError(t, err)
				require.NoError(t, out.Remove(gamePath))
			}

			cfg := Settings{Root: root, OnlineCovers: true, SaveCovers: true}
			idx, err := Scan(cfg)
			require.NoError(t, err)
			require.Len(t, idx.Catalog.Games, 1)
			game := idx.Catalog.Games[0]
			require.Equal(t, uint32(0x4d5309c9), game.XboxTitleID)
			coverID, version, _ := strings.Cut(game.Art, "-")
			require.Equal(t, xbox360CoverVersion, version)
			require.NoError(t, idx.readRecords(t.Context(), storage, nil, nil))
			idx.saveCatalog(storage, idx.prepareCatalog())
			cached := loadCatalog(storage, cfg)
			require.NotNil(t, cached)
			require.Equal(t, idx.covers, cached.covers)

			var source bytes.Buffer
			require.NoError(t, jpeg.Encode(&source, image.NewGray(image.Rect(0, 0, 2, 3)), nil))
			original := thumbnailClient
			t.Cleanup(func() { thumbnailClient = original })
			var requested []string
			thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				require.Empty(t, r.Header.Get("Authorization"))
				requested = append(requested, r.URL.String())
				if r.URL.Host == "xenia-manager.github.io" {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
				}
				return coverResponse(source.Bytes()), nil
			})}
			cover, meta, err := cached.Cover(t.Context(), storage, coverID)
			require.NoError(t, err)
			data, err := io.ReadAll(cover)
			require.NoError(t, err)
			require.NoError(t, cover.Close())
			require.Equal(t, "cover.png", meta.Name)
			require.Equal(t, xbox360CoverVersion, meta.Version)
			decoded, err := png.DecodeConfig(bytes.NewReader(data))
			require.NoError(t, err)
			require.Equal(t, 3, decoded.Height)
			require.Equal(t, []string{
				"https://xenia-manager.github.io/x360db/titles/4D5309C9/artwork/boxart.jpg",
				"https://raw.githubusercontent.com/xenia-manager/x360db/main/titles/4D5309C9/artwork/boxart.jpg",
			}, requested)
			saved, err := os.ReadFile(filepath.Join(root, "Xbox 360/Tater Tube/covers/Sample [DEADBEEF]/00007000/ABCDEF01.png"))
			require.NoError(t, err)
			require.Equal(t, data, saved)
			cover, _, err = cached.Cover(t.Context(), storage, coverID)
			require.NoError(t, err)
			require.NoError(t, cover.Close())
			require.Len(t, requested, 2)

			cfg.OnlineCovers, cfg.SaveCovers = false, false
			local, err := Scan(cfg)
			require.NoError(t, err)
			require.Empty(t, local.covers)
			id, _, _ := strings.Cut(local.Catalog.Games[0].Art, "-")
			file, _, err := local.Open(id)
			require.NoError(t, err)
			require.NoError(t, file.Close())
		})
	}
}

func TestXbox360CoverOutageIsNotCachedAsMissing(t *testing.T) {
	idx := &Index{}
	dir := t.TempDir()
	const id = "x360-test"
	src := coverSource{endpoint: "https://xenia-manager.github.io/cover", fallback: "https://raw.githubusercontent.com/cover", version: xbox360CoverVersion}
	primaryDown := true
	original := thumbnailClient
	t.Cleanup(func() { thumbnailClient = original })
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if primaryDown && r.URL.Host == "xenia-manager.github.io" {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
	})}
	_, err := idx.coverData(t.Context(), dir, id, src, false)
	require.Error(t, err)
	require.False(t, errors.Is(err, fs.ErrNotExist))
	marker := filepath.Join(dir, "covers", id+".png.miss")
	require.NoFileExists(t, marker)
	primaryDown = false
	_, err = idx.coverData(t.Context(), dir, id, src, false)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.FileExists(t, marker)
}
