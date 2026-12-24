package api

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestXboxVideoProfileNegotiation(t *testing.T) {
	for _, tc := range []struct {
		quality, display, codec, want string
	}{
		{"", "wide", "mpeg4", xboxRetroFormat},
		{"dvd", "", "", xboxDVDStandard},
		{"dvd", "wide", "", xboxDVDWide},
		{"dvd", "", "mpeg4", xboxXvidStandard},
		{"dvd", "wide", "mpeg4", xboxXvidWide},
	} {
		if got := xboxVideoFormat(tc.quality, tc.display, tc.codec); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestRetroXboxStreams(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	input := filepath.Join(t.TempDir(), "bars.mkv")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "color=red:size=360x240:rate=24", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "1", "-vf", "setsar=32/27", "-c:v", "ffv1", "-c:a", "pcm_s16le", input).CombinedOutput(); err != nil {
		t.Fatalf("create fixture %v %s", err, out)
	}
	for _, profile := range []string{xboxRetroFormat, xboxAudioFormat, xboxDVDStandard, xboxDVDWide, xboxXvidStandard, xboxXvidWide} {
		w := httptest.NewRecorder()
		xboxLocal(w, httptest.NewRequest("GET", "/", nil), ffmpeg, input, profile)
		data := w.Body.Bytes()
		if w.Code != 200 || w.Header().Get("X-Tater-Output") != profile {
			t.Fatal(w.Code)
		}
		if profile == xboxAudioFormat {
			if len(data) != 192000 {
				t.Fatalf("pcm bytes %d", len(data))
			}
			continue
		}
		start := bytes.Index(data, []byte("movi"))
		if start < 0 || string(data[:4]) != "RIFF" {
			t.Fatal("missing AVI header")
		}
		codec := xboxVideoCodec(profile)
		if codec == "mpeg4" {
			if !bytes.Contains(data[:start], []byte("XVID")) {
				t.Fatal("missing XVID tag")
			}
			cmd := exec.Command(ffmpeg, "-loglevel", "error", "-f", "avi", "-i", "pipe:0", "-frames:v", "1",
				"-pix_fmt", "rgb24", "-threads:v", "1", "-f", "rawvideo", "pipe:1")
			cmd.Stdin = bytes.NewReader(data)
			pixels, err := cmd.Output()
			if err != nil || len(pixels) != 720*480*3 {
				t.Fatalf("Xvid decoded frame %d bytes: %v", len(pixels), err)
			}
			red := func(y int) bool {
				pixel := pixels[(y*720+360)*3:]
				return pixel[0] > 195 && pixel[1] < 40 && pixel[2] < 40
			}
			if !red(68) || !red(411) || red(52) != (profile == xboxXvidWide) || red(427) != (profile == xboxXvidWide) {
				t.Fatalf("%s lost the source's 16:9 display aspect", profile)
			}
		}
		frames, samples := 0, 0
		for pos := start + 4; pos+8 <= len(data); {
			size := int(binary.LittleEndian.Uint32(data[pos+4:]))
			switch string(data[pos : pos+4]) {
			case "00dc", "00db":
				if profile == xboxRetroFormat {
					if size != 320*240*2 {
						t.Fatalf("frame size %d", size)
					}
					if frames == 0 {
						pixels := data[pos+8 : pos+8+size]
						red := func(y int) bool {
							return binary.LittleEndian.Uint16(pixels[(y*320+160)*2:])&0x7c00 > 0x6000
						}
						if red(26) || !red(34) || !red(205) || red(213) {
							t.Fatal("legacy AVI did not letterbox the anamorphic source to 16:9")
						}
					}
				} else if codec == "mjpeg" && frames == 0 {
					image, err := jpeg.Decode(bytes.NewReader(data[pos+8 : pos+8+size]))
					if err != nil {
						t.Fatal(err)
					}
					if image.Bounds().Dx() != 720 || image.Bounds().Dy() != 480 {
						t.Fatalf("DVD JPEG frame %v", image.Bounds())
					}
					red := func(y int) bool {
						r, g, b, _ := image.At(360, y).RGBA()
						return r > 50000 && g < 10000 && b < 10000
					}
					if !red(68) || !red(411) ||
						red(52) != (profile == xboxDVDWide) || red(427) != (profile == xboxDVDWide) {
						t.Fatalf("%s lost the source's 16:9 display aspect", profile)
					}
				}
				frames++
			case "01wb":
				samples += size
			}
			pos += 8 + size + size%2
		}
		wantFrames := 24
		if codec == "mjpeg" {
			wantFrames = 15
		}
		if frames != wantFrames || samples != 192000 {
			t.Fatalf("%d frames %d bytes", frames, samples)
		}
	}
}
func TestXboxTunerRejectsInvalidInput(t *testing.T) {
	for _, test := range []struct {
		host, channel string
		want          int
	}{{"", "lineup", 503}, {"127.0.0.1", "1", 503}, {"192.168.1.100", "../path", 400}} {
		t.Setenv("TATER_XBOX_HDHR", test.host)
		w := httptest.NewRecorder()
		xboxTuner(w, httptest.NewRequest("GET", "/?xbox_tuner="+test.channel, nil), "")
		if w.Code != test.want {
			t.Fatal(w.Code)
		}
	}
}
