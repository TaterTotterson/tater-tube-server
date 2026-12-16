// Package background coordinates automatic work with media playback.
package background

import (
	"context"
	"time"
)

// Playback reports whether a viewer needs priority. A nil signal lets
// interactive work use the same scanners without waiting for idle time.
type Playback func() bool

func (p Playback) Active() bool { return p != nil && p() }

// Wait never changes the user's queue controls. The owner must release any
// locks needed by playback, manual operations or shutdown before waiting.
func (p Playback) Wait(ctx context.Context) error {
	if ctx.Err() != nil || !p.Active() {
		return ctx.Err()
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if !p.Active() {
				return ctx.Err()
			}
		}
	}
}

// Checkpoint is for a single sequential walk. Avoid locking the stream
// history for every directory entry on large libraries.
func (p Playback) Checkpoint(ctx context.Context) func() error {
	var next time.Time
	return func() error {
		if p != nil && !time.Now().Before(next) {
			if err := p.Wait(ctx); err != nil {
				return err
			}
			next = time.Now().Add(250 * time.Millisecond)
		}
		return ctx.Err()
	}
}
