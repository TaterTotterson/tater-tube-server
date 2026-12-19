package gamelibrary

import (
	"context"
	"errors"
	"io/fs"
	"sync"

	"github.com/TaterTotterson/tater-tube-server/internal/artwork"
	"golang.org/x/sync/singleflight"
)

// Local and Eligible are fixed at scan time. Results count games, not HTTP
// requests: a single Libretro image can supply several ROMs.
type CoverProgress struct {
	Downloading bool   `json:"downloading"`
	Local       int    `json:"local"`
	Eligible    int    `json:"eligible"`
	Found       int    `json:"found"`
	Missing     int    `json:"missing"`
	Failed      int    `json:"failed"`
	Active      int    `json:"active"`
	Current     string `json:"current"`
	LastFound   string `json:"lastFound"`
	Error       string `json:"error"`
}

type coverResult struct {
	found, missing, failed int
	message                string
}

type coverTracker struct {
	requests singleflight.Group
	mu       sync.Mutex
	stats    CoverProgress
	active   map[string]string
	results  map[string]coverResult
}

func (t *coverTracker) snapshot() CoverProgress {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.stats
	s.Active = len(t.active)
	for _, title := range t.active {
		s.Current = title
		break
	}
	return s
}

func (t *coverTracker) start(id, title string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active == nil {
		t.active = make(map[string]string)
	}
	t.active[id] = title
}

func (t *coverTracker) finish(id string, src coverSource, found int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.active, id)
	if errors.Is(err, context.Canceled) || errors.Is(err, errLookupBusy) {
		return
	}
	if t.results == nil {
		t.results = make(map[string]coverResult)
	}
	r := coverResult{found: found}
	if err != nil {
		if message := artwork.WriteMessage(err); message != "" {
			r.failed = len(src.targets) - found
			r.message = message
		} else if errors.Is(err, fs.ErrNotExist) {
			r.missing = len(src.targets)
		} else {
			r.failed = len(src.targets)
		}
	}
	old := t.results[id]
	t.results[id] = r
	t.stats.Found += r.found - old.found
	t.stats.Missing += r.missing - old.missing
	t.stats.Failed += r.failed - old.failed
	if found > old.found {
		t.stats.LastFound = src.title
	}
	if r.message != "" {
		t.stats.Error = r.message
	} else if old.message != "" && old.message == t.stats.Error {
		t.stats.Error = ""
		for _, other := range t.results {
			if other.message != "" {
				t.stats.Error = other.message
				break
			}
		}
	}
}
