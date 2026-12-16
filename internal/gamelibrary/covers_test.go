package gamelibrary

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (fn fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestGameCovers(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	fixture(t, root, "NES/My & Test (USA).nes", "test")
	idx, err := Scan(Settings{Root: root})
	if err != nil || len(idx.covers) != 0 {
		t.Fatal("unexpected online artwork", err)
	}
	idx, err = Scan(Settings{Root: root, OnlineCovers: true})
	if err != nil || len(idx.covers) != 1 {
		t.Fatal(err)
	}
	id := strings.Split(idx.Catalog.Games[0].Art, "-")[0]
	original := thumbnailClient
	defer func() { thumbnailClient = original }()
	calls := 0
	thumbnailClient = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.URL.Host != "raw.githubusercontent.com" || !strings.HasSuffix(r.URL.Path, "/Named_Boxarts/My _ Test (USA).png") {
			t.Fatal(r)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(&buf)}, nil
	})}
	for range 2 {
		f, meta, err := idx.Cover(context.Background(), dir, id)
		if err != nil || meta.Size <= 0 {
			t.Fatal(err)
		}
		f.Close()
	}
	if calls != 1 {
		t.Fatal("cover cache miss")
	}
	fixture(t, root, "NES/My & Test (USA).png", "local artwork")
	idx, err = Scan(Settings{Root: root, OnlineCovers: true})
	if err != nil || len(idx.covers) != 0 || idx.Catalog.Games[0].Art == "" {
		t.Fatal("did not prefer local cover")
	}
}
