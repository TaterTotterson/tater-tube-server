//go:build !linux

package tatermount

import (
	"context"
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

func Start(context.Context, *taterpak.Store) {}
