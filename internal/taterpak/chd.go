package taterpak

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ErrCHDLayout = errors.New("CHD cannot be expanded to this system's supported disc layout")

type chdLayout struct {
	bytes         int64
	tracks        int
	pregapEntries []int
}

// extractCHD only writes into private staging. chdman needs a path for
// seeking, so the packer supplies a pinned copy of the library file.
func extractCHD(ctx context.Context, input, destination, name, format string) error {
	helper, err := exec.LookPath("chdman")
	if err != nil {
		return errors.New("CHD packing requires chdman on the server PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	info, err := exec.CommandContext(ctx, helper, "info", "-i", input).Output()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("cannot inspect CHD: %w", err)
	}
	layout, err := readCHDLayout(string(info), format)
	if err != nil {
		return err
	}
	// The info command truncates track metadata. Read the complete pregap
	// record where a pregap could contain subchannel data.
	for _, index := range layout.pregapEntries {
		meta, err := exec.CommandContext(ctx, helper, "dumpmeta", "-i", input, "-t", "CHT2", "-ix", strconv.Itoa(index)).Output()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("cannot inspect CHD pregap: %w", err)
		}
		if !slices.Contains(strings.Fields(strings.TrimRight(string(meta), "\x00")), "PGSUB:NONE") {
			return ErrCHDLayout
		}
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	output := stem + "." + format
	args := []string{"extractraw", "-i", input, "-o", "./" + output}
	if format == "cue" {
		args = []string{"extractcd", "-i", input, "-o", "./" + output, "-ob", "./" + stem + ".bin"}
	}
	cmd := exec.CommandContext(ctx, helper, args...)
	cmd.Dir = destination
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("chdman could not extract the disc: %w", err)
	}
	if format == "iso" {
		if file, err := os.Stat(filepath.Join(destination, output)); err != nil || !file.Mode().IsRegular() ||
			file.Size() != layout.bytes {
			return ErrCHDLayout
		}
		return nil
	}
	return checkCHDCue(destination, stem, layout.tracks)
}

// A CHD extension alone does not identify a CD, DVD, GD-ROM or hard disk.
// Reject layouts whose session or subchannel data cannot survive BIN/CUE.
func readCHDLayout(info, format string) (chdLayout, error) {
	var layout chdLayout
	var cds, dvds, modernTracks int
	modernIndex := -1
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Logical size:") {
			fields := strings.Fields(strings.TrimPrefix(line, "Logical size:"))
			if len(fields) != 0 {
				layout.bytes, _ = strconv.ParseInt(strings.ReplaceAll(fields[0], ",", ""), 10, 64)
			}
		}
		if strings.HasPrefix(line, "Parent SHA1:") {
			return chdLayout{}, ErrCHDLayout
		}
		if strings.HasPrefix(line, "Metadata:") {
			_, tag, _ := strings.Cut(line, "Tag='")
			tag, _, _ = strings.Cut(tag, "'")
			modernIndex = -1
			switch tag {
			case "CHTR":
				cds++
			case "CHT2":
				modernIndex = modernTracks
				modernTracks++
				cds++
			case "DVD ":
				dvds++
			case "CHCD", "CHSE", "CHGD", "CHGT", "GDDD", "AVAV", "AVLD":
				return chdLayout{}, ErrCHDLayout
			}
		}
		if strings.HasPrefix(line, "TRACK:") {
			fields := strings.Fields(line)
			if !slices.Contains(fields, "SUBTYPE:NONE") {
				return chdLayout{}, ErrCHDLayout
			}
			if modernIndex >= 0 && !slices.Contains(fields, "PREGAP:0") {
				layout.pregapEntries = append(layout.pregapEntries, modernIndex)
			}
			layout.tracks++
		}
	}
	if layout.bytes <= 0 || layout.bytes > 128<<30 {
		return chdLayout{}, ErrCHDLayout
	}
	switch {
	case format == "cue" && dvds == 0 && cds > 0 && cds <= 99 && layout.tracks == cds:
		return layout, nil
	case format == "iso" && cds == 0 && dvds == 1 && layout.bytes%2048 == 0:
		return layout, nil
	default:
		return chdLayout{}, ErrCHDLayout
	}
}

func checkCHDCue(dir, stem string, expectedTracks int) error {
	cue := filepath.Join(dir, stem+".cue")
	info, err := os.Stat(cue)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return ErrCHDLayout
	}
	data, err := os.ReadFile(cue)
	if err != nil {
		return err
	}
	bin := stem + ".bin"
	files, tracks := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "FILE ") {
			if line != fmt.Sprintf("FILE %q BINARY", bin) {
				return ErrCHDLayout
			}
			files++
		}
		if strings.HasPrefix(line, "TRACK ") {
			tracks++
		}
	}
	info, err = os.Stat(filepath.Join(dir, bin))
	if files != 1 || tracks != expectedTracks || err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ErrCHDLayout
	}
	return nil
}
