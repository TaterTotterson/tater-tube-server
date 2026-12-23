package taterpak

import (
	"errors"
	"slices"
	"testing"
)

func TestCHDLayouts(t *testing.T) {
	const header = "Logical size: 131,072 bytes\n"
	const cd = "Metadata: Tag='CHT2'  Index=0\n TRACK:1 TYPE:MODE2_RAW SUBTYPE:NONE FRAMES:53 PREGAP:150\n"
	const dvd = "Metadata: Tag='DVD ' Index=0\n"
	for _, test := range []struct {
		name, format, info string
		tracks             int
		pregaps            []int
		unsupported        bool
	}{
		{name: "cd", format: "cue", info: cd, tracks: 1, pregaps: []int{0}},
		{name: "dvd", format: "iso", info: dvd},
		{name: "wrong format", format: "cue", info: dvd, unsupported: true},
		{name: "parent", format: "cue", info: "Parent SHA1: source\n" + cd, unsupported: true},
		{name: "GD-ROM", format: "cue", info: "Metadata: Tag='CHGD'  Index=0\n", unsupported: true},
		{name: "subchannel", format: "cue",
			info: "Metadata: Tag='CHT2' Index=0\n TRACK:1 TYPE:MODE1_RAW SUBTYPE:RW", unsupported: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			layout, err := readCHDLayout(header+test.info, test.format)
			if test.unsupported {
				if !errors.Is(err, ErrCHDLayout) {
					t.Fatalf("expected unsupported layout, got %v", err)
				}
				return
			}
			if err != nil || layout.bytes != 131072 || layout.tracks != test.tracks ||
				!slices.Equal(layout.pregapEntries, test.pregaps) {
				t.Fatalf("unexpected CHD layout %#v or error %v", layout, err)
			}
		})
	}
}
