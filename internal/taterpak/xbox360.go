package taterpak

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The bundled iso2god helper trims the XDVDFS image at the last used byte
// before writing its GoD parts. Resolve it beside the server or worker so
// installed releases do not depend on the host's PATH.
func xbox360Converter() (string, error) {
	if configured := os.Getenv("TATERPAK_ISO2GOD"); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", fs.ErrInvalid
		}
		return exec.LookPath(configured)
	}
	if exe, err := os.Executable(); err == nil {
		if found, err := exec.LookPath(filepath.Join(filepath.Dir(exe), "tater-iso2god")); err == nil {
			return found, nil
		}
	}
	if codec, err := worker(); err == nil {
		if found, err := exec.LookPath(filepath.Join(filepath.Dir(codec), "tater-iso2god")); err == nil {
			return found, nil
		}
	}
	return "", errors.New("Xbox 360 ISO converter is unavailable")
}

func Xbox360ConverterAvailable() bool {
	_, err := xbox360Converter()
	return err == nil
}

func ConvertXbox360ISO(ctx context.Context, source, dest string) error {
	bin, err := xbox360Converter()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	command := exec.CommandContext(ctx, bin, "--trim", source, dest)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("Xbox 360 ISO conversion failed: %w: %.500s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
