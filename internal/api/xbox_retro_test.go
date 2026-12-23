package api

import (
	"bytes"
	"encoding/binary"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRetroXboxStreams(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	input := filepath.Join(t.TempDir(), "bars.mkv")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=384x216:rate=24", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "1", "-c:v", "ffv1", "-c:a", "pcm_s16le", input).CombinedOutput(); err != nil {
		t.Fatalf("create fixture %v %s", err, out)
	}
	for _, profile := range []string{xboxRetroFormat, xboxAudioFormat} {
		w := httptest.NewRecorder()
		xboxLocal(w, httptest.NewRequest("GET", "/?retro_output="+profile, nil), ffmpeg, input)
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
		frames, samples := 0, 0
		for pos := start + 4; pos+8 <= len(data); {
			size := int(binary.LittleEndian.Uint32(data[pos+4:]))
			switch string(data[pos : pos+4]) {
			case "00dc", "00db":
				if size != 320*240*2 {
					t.Fatalf("frame size %d", size)
				}
				frames++
			case "01wb":
				samples += size
			}
			pos += 8 + size + size%2
		}
		if frames != 24 || samples != 192000 {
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
