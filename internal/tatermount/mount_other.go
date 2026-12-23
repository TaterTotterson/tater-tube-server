//go:build !linux

package tatermount

import (
	"context"
	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
)

func Start(context.Context, *gamelibrary.Library, string) {}
