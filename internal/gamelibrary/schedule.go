package gamelibrary

import (
	"context"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/background"
)

// Zero values preserve existing settings files and their catalog fingerprints.
func (s Settings) intervals() (full, check time.Duration) {
	hours, minutes := s.FullScanHours, s.ChangeCheckMinutes
	if hours < 1 || hours > 168 {
		hours = 6
	}
	if minutes < 1 || minutes > 1440 {
		minutes = 5
	}
	return time.Duration(hours) * time.Hour, time.Duration(minutes) * time.Minute
}

type scanKind uint8

const (
	noScan scanKind = iota
	checkFolders
	fullScan
)

// Called with l.mu held. Full scans also satisfy a folder check. A quick
// check never pushes out the next full scan, even on a busy library.
func (l *Library) due(now time.Time) scanKind {
	if l.settings == nil || l.settings.Root == "" || !l.settings.Automatic {
		return noScan
	}
	cfg := l.settings
	full, check := cfg.intervals()
	if !now.Before(l.fullAt.Add(full)) {
		return fullScan
	}
	if now.Before(l.checkedAt.Add(check)) {
		return noScan
	}
	if l.idx == nil || l.idx.dirs == nil || (l.idx.managed != nil && l.idx.managed.dirty.Load()) {
		// Startup may have restored a disk catalog while the NAS was offline.
		return fullScan
	}
	return checkFolders
}

func (l *Library) finishedScan(quick bool) {
	l.checkedAt = time.Now()
	if !quick {
		l.fullAt = l.checkedAt
	}
}

// RunSchedule runs scheduled library scans and folder checks.
// The timer only checks in-memory deadlines. No disk or share access until due.
func (l *Library) RunSchedule(ctx context.Context, dir string, playback background.Playback) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			l.start(ctx, dir, nil, playback, true)
		}
	}
}
