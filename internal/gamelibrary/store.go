package gamelibrary

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/background"
)

type Library struct {
	mu        sync.Mutex
	idx       *Index
	importing *Index
	dir       string
	running   bool
	failure   string
}
type Dashboard struct {
	Covers   CoverProgress `json:"covers"`
	Settings Settings      `json:"settings"`
	Folders  []Folder      `json:"folders"`
	Systems  []System      `json:"systems"`
	Games    int           `json:"games"`
	BIOS     int           `json:"biosCount"`
	Skipped  int           `json:"skipped"`
	Scanned  time.Time     `json:"scanned"`
	Running  bool          `json:"running"`
	Failure  string        `json:"failure"`
}

func (l *Library) Dashboard() Dashboard {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := Dashboard{Settings: Settings{Automatic: true}, Systems: Systems, Running: l.running, Failure: l.failure}
	idx := l.idx
	// Show the import while players continue to use the previous snapshot.
	if l.importing != nil {
		idx = l.importing
	}
	if idx != nil {
		d.Settings = idx.Settings
		d.Covers = idx.artwork.snapshot()
		d.Covers.Importing = l.importing != nil
		d.Folders = idx.Folders
		d.Games = len(idx.Catalog.Games)
		d.Skipped = idx.Skipped
		d.Scanned = idx.Scanned
		for _, files := range idx.Catalog.BIOS {
			d.BIOS += len(files)
		}
	}
	return d
}
func (l *Library) Snapshot() (*Index, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idx, l.dir
}
func write(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	return os.Rename(f.Name(), file)
}
func store(file string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return write(file, data)
}

// One immutable snapshot serves readers while a replacement is built.
func (l *Library) Start(dir string, requested *Settings) bool {
	return l.start(context.Background(), dir, requested, nil)
}

func (l *Library) StartAutomatic(ctx context.Context, dir string, playback background.Playback) bool {
	return l.start(ctx, dir, nil, playback)
}

func (l *Library) start(ctx context.Context, dir string, requested *Settings, playback background.Playback) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		return false
	}
	var cfg Settings
	if requested != nil {
		cfg = *requested
	} else {
		if l.dir == dir && l.idx != nil && (!l.idx.Settings.Automatic || l.idx.Settings.Root == "") && l.failure == "" {
			return true
		}
		data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
		if err != nil || json.Unmarshal(data, &cfg) != nil {
			l.failure = "Could not read game library settings"
			return false
		}
	}
	if l.dir != dir {
		l.idx = nil
		l.dir = dir
	}
	l.running = true
	l.failure = ""
	go func() {
		idx, err := scan(cfg, playback.Checkpoint(ctx))
		if err == nil && requested != nil {
			err = store(filepath.Join(dir, "settings.json"), cfg)
			if err == nil && cfg.OnlineCovers && cfg.SaveCovers {
				l.mu.Lock()
				l.importing = idx
				l.mu.Unlock()
				idx.saveCachedCovers(dir)
			}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		l.importing = nil
		l.running = false
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			l.failure = err.Error()
			if l.idx == nil && requested == nil {
				l.idx = &Index{Settings: cfg}
			}
			return
		}
		l.idx = idx
	}()
	return true
}

type Activity struct {
	Favorite bool  `json:"favorite"`
	Seconds  int64 `json:"seconds"`
	Recent   int64 `json:"recent"`
	Hidden   bool  `json:"hidden"`
}
type Event struct {
	Game     string `json:"game"`
	ID       string `json:"id"`
	Favorite *bool  `json:"favorite,omitempty"`
	Hidden   *bool  `json:"hidden,omitempty"`
	Seconds  int64  `json:"seconds,omitempty"`
}
type History struct {
	Activities map[string]Activity `json:"activities"`
	Seen       []string            `json:"seen"`
}

var ErrInvalid = errors.New("invalid game data")
var ErrConflict = errors.New("another player updated this save")
var activityKey = regexp.MustCompile(`^[0-9a-f]{64}(:[a-z0-9][a-z0-9._-]{0,63})?$`)
var validID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (l *Library) Activity(events []Event) (map[string]Activity, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.idx == nil || len(events) > 1000 {
		return nil, ErrInvalid
	}
	h := History{Activities: map[string]Activity{}}
	file := filepath.Join(l.dir, "history.json")
	data, err := os.ReadFile(file)
	if err == nil {
		if json.Unmarshal(data, &h) != nil || h.Activities == nil {
			return nil, ErrInvalid
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if len(events) == 0 {
		return h.Activities, nil
	}
	seen := map[string]bool{}
	for _, id := range h.Seen {
		seen[id] = true
	}
	for _, ev := range events {
		if len(ev.ID) < 10 || len(ev.ID) > 64 || ev.Seconds < 0 || ev.Seconds > 31*86400 {
			return nil, ErrInvalid
		}
		if seen[ev.ID] || !activityKey.MatchString(ev.Game) || l.idx.games[ev.Game[:64]] == nil {
			continue
		}
		seen[ev.ID] = true
		h.Seen = append(h.Seen, ev.ID)
		a := h.Activities[ev.Game]
		if ev.Favorite != nil {
			a.Favorite = *ev.Favorite
		} else if ev.Hidden != nil {
			a.Hidden = *ev.Hidden
		} else {
			a.Seconds += ev.Seconds
			a.Recent = time.Now().UnixMilli()
		}
		h.Activities[ev.Game] = a
	}
	h.Seen = h.Seen[max(0, len(h.Seen)-4096):]
	return h.Activities, store(file, h)
}

// Saves belong to the household. Profiles are namespaced by the authenticated
// player, never an identifier supplied by the client.
var validSlot = regexp.MustCompile(`^(?:sram|state-[0-9a-f]{64}|port-[a-z0-9][a-z0-9._-]{0,63})$`)

func (l *Library) Blob(player, game, slot, base string, data []byte, put bool) ([]byte, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.idx == nil || l.idx.Settings.Root == "" {
		return nil, "", ErrInvalid
	}
	var file string
	limit := 64 << 20
	if game == "controller" && slot == "profile" && player != "" {
		file = filepath.Join(l.dir, "controllers", hash(player))
		limit = 1 << 20
	} else if validID.MatchString(game) && l.idx.games[game] != nil && validSlot.MatchString(slot) {
		file = filepath.Join(l.dir, "saves", game, slot)
	} else {
		return nil, "", ErrInvalid
	}
	prior, err := os.ReadFile(file)
	rev := "new"
	if err == nil {
		rev = hash(string(prior))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	if !put {
		return prior, rev, nil
	}
	if len(data) == 0 || len(data) > limit {
		return nil, "", ErrInvalid
	}
	if base != rev {
		return nil, rev, ErrConflict
	}
	if strings.HasPrefix(slot, "state-") && rev == "new" {
		if entries, _ := os.ReadDir(filepath.Dir(file)); len(entries) > 32 {
			return nil, "", ErrInvalid
		}
	}
	return nil, hash(string(data)), write(file, data)
}
