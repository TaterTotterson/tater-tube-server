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
	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

type Library struct {
	packing           Packing
	stopPack          context.CancelFunc
	Paks              taterpak.Store
	mu                sync.Mutex
	idx               *Index
	settings          *Settings
	covers            *coverBatch
	dir               string
	active            *scanTask
	fullAt, checkedAt time.Time
	failure           string
}

type scanTask struct {
	manual bool
	quick  bool
	cancel context.CancelFunc
}

// Explicit saves must finish applying their settings. A scheduled refresh
// can yield to a user action against the last published catalog.
func (l *Library) saving() bool { return l.active != nil && l.active.manual }

// Called with l.mu held, only after the incoming request is accepted.
func (l *Library) stopRefresh() {
	if l.active != nil {
		l.active.cancel()
		l.active = nil
	}
}

type coverBatch struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type Dashboard struct {
	PackingRevision string          `json:"packingRevision"`
	Storage         []SystemStorage `json:"storage"`
	Packing         Packing         `json:"packing"`
	Cache           taterpak.Stats  `json:"cache"`
	TaterMount      bool            `json:"taterMount"`
	Archives        int             `json:"archives"`
	Worker          bool            `json:"taterpakAvailable"`
	SwitchKeysReady bool            `json:"switchKeysReady"`
	Covers          CoverProgress   `json:"covers"`
	Settings        Settings        `json:"settings"`
	Folders         []Folder        `json:"folders"`
	Systems         []System        `json:"systems"`
	Games           int             `json:"games"`
	LibraryFiles    int             `json:"libraryFiles"`
	LibraryBytes    int64           `json:"libraryBytes"`
	BIOS            int             `json:"biosCount"`
	Skipped         int             `json:"skipped"`
	Scanned         time.Time       `json:"scanned"`
	Running         bool            `json:"running"`
	Checking        bool            `json:"checking"`
	Checked         time.Time       `json:"checked"`
	Saving          bool            `json:"saving"`
	Failure         string          `json:"failure"`
}

func (l *Library) Dashboard() Dashboard {
	l.mu.Lock()
	d := Dashboard{Settings: Settings{Automatic: true}, Systems: Systems, Running: l.active != nil, Saving: l.saving(), Failure: l.failure}
	d.Packing = l.packing
	d.Checking = l.active != nil && l.active.quick
	d.Checked = l.checkedAt
	d.Cache = l.Paks.Stats()
	idx, batch := l.idx, l.covers
	if l.settings != nil {
		d.Settings = *l.settings
	}
	l.mu.Unlock()
	d.Worker = taterpak.Available()
	if idx != nil {
		if idx.managed != nil {
			d.PackingRevision = idx.managed.revision
			d.Storage = idx.managed.summary
		}
		d.Archives = idx.Archives
		d.Covers = idx.artwork.snapshot()
		d.Covers.Downloading = batch != nil
		d.Folders = idx.Folders
		d.Games = len(idx.Catalog.Games)
		d.LibraryFiles, d.LibraryBytes = idx.libraryFiles, idx.libraryBytes
		d.Skipped = idx.Skipped
		d.Scanned = idx.Scanned
		for _, files := range idx.Catalog.BIOS {
			d.BIOS += len(files)
		}
	}
	return d
}

// Count stored source files once. A TaterPak can expose several playable
// members in the catalog but occupies one archive on disk.
func (idx *Index) libraryStorageTotals() (int, int64) {
	seen := make(map[string]bool, len(idx.files))
	files, bytes := 0, int64(0)
	for _, entry := range idx.files {
		rel, size := entry.rel, entry.file.Size
		if entry.root == idx.Settings.Root {
			if archive := idx.packed[entry.rel]; archive != nil {
				rel, size = archive.Rel, archive.Source.Size()
			} else if cached := idx.cachedPaks[entry.rel]; cached.Rel != "" {
				rel, size = cached.Rel, cached.Stored
			}
		}
		key := entry.root + "\x00" + rel
		if seen[key] {
			continue
		}
		seen[key] = true
		files++
		bytes += size
	}
	return files, bytes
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

// MigrateStorage copies an older game store to its permanent location. Publish
// the copy after all files are in place so an interrupted copy can be retried.
func MigrateStorage(dir, legacyDir string) error {
	if dir == legacyDir {
		return nil
	}
	if info, err := os.Stat(dir); err == nil {
		if !info.IsDir() {
			return &fs.PathError{Op: "open game library", Path: dir, Err: fs.ErrInvalid}
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(legacyDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".games-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.CopyFS(stage, os.DirFS(legacyDir)); err != nil {
		return err
	}
	return os.Rename(stage, dir)
}

// One immutable snapshot serves readers while a replacement is built.
func (l *Library) Start(dir string, requested *Settings) bool {
	return l.StartManual(context.Background(), dir, requested)
}

func (l *Library) StartManual(ctx context.Context, dir string, requested *Settings) bool {
	return l.start(ctx, dir, requested, nil, false)
}

func (l *Library) StartBackground(ctx context.Context, dir string, playback background.Playback) bool {
	return l.start(ctx, dir, nil, playback, false)
}

func (l *Library) start(ctx context.Context, dir string, requested *Settings, playback background.Playback, scheduled bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.packing.Running || l.saving() || (requested == nil && l.active != nil) {
		return false
	}
	if requested == nil && l.covers != nil {
		// Keep the current cover pass moving even if it takes several scan intervals.
		return true
	}
	var cfg Settings
	quick := false
	if scheduled {
		kind := l.due(time.Now())
		if kind == noScan || l.dir != dir || ctx.Err() != nil {
			return false
		}
		quick = kind == checkFolders
		cfg = *l.settings
	} else if requested != nil {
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
		l.settings = nil
		l.dir = dir
	}
	if requested == nil {
		l.settings = &cfg
	}
	l.stopRefresh()
	scanCtx, cancel := context.WithCancel(ctx)
	task := &scanTask{manual: requested != nil, quick: quick, cancel: cancel}
	l.active = task
	l.failure = ""
	previous := l.covers
	if previous != nil {
		previous.cancel()
	}
	go l.scanAndDownload(ctx, scanCtx, dir, cfg, task, playback, previous)
	return true
}

func (l *Library) scanAndDownload(parent, ctx context.Context, dir string, cfg Settings, task *scanTask, playback background.Playback, previous *coverBatch) {
	defer task.cancel()
	if previous != nil {
		<-previous.done
	}
	lastIndex, _ := l.Snapshot()
	if task.manual {
		lastIndex = nil
	} else if lastIndex == nil && cfg.Root != "" {
		if cached := loadCatalog(dir, cfg); cached != nil {
			l.mu.Lock()
			if l.active == task && ctx.Err() == nil {
				l.idx = cached
				l.Paks.Configure(cfg.TaterPak)
				lastIndex = cached
			}
			l.mu.Unlock()
		}
	}
	var idx *Index
	var err error
	if task.quick {
		idx, err = checkChanges(ctx, lastIndex, playback.Checkpoint(ctx))
	} else {
		idx, err = scan(ctx, cfg, playback.Checkpoint(ctx), lastIndex)
	}
	if err == nil && idx != nil && ctx.Err() == nil {
		err = idx.readRecords(ctx, dir, lastIndex, nil)
	}
	var snapshot []byte
	if err == nil && idx != nil && ctx.Err() == nil {
		snapshot = idx.prepareCatalog()
	}
	l.mu.Lock()
	// A canceled filesystem call can return after its replacement. It must
	// never publish or clear a newer task.
	if l.active != task {
		l.mu.Unlock()
		return
	}
	l.active = nil
	if ctx.Err() != nil {
		l.mu.Unlock()
		return
	}
	if err == nil && idx == nil {
		l.finishedScan(true)
		l.mu.Unlock()
		return
	}
	if err == nil && task.manual {
		err = store(filepath.Join(dir, "settings.json"), cfg)
	}
	if err != nil {
		l.failure = err.Error()
		l.finishedScan(task.quick)
		l.mu.Unlock()
		return
	}
	idx.saveCatalog(dir, snapshot)
	l.finishedScan(task.quick)
	l.idx = idx
	l.Paks.Configure(cfg.TaterPak)
	l.settings = &idx.Settings
	if !cfg.SaveCovers || len(idx.covers) == 0 {
		l.mu.Unlock()
		return
	}
	coverCtx, cancel := context.WithCancel(parent)
	batch := &coverBatch{cancel: cancel, done: make(chan struct{})}
	l.covers = batch
	l.mu.Unlock()

	idx.downloadCovers(coverCtx, dir)
	cancel()
	l.mu.Lock()
	l.covers = nil
	close(batch.done)
	l.mu.Unlock()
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
	Playback   map[string]int64    `json:"playback,omitempty"`
	PlayOrder  []string            `json:"play_order,omitempty"`
}

var ErrInvalid = errors.New("invalid game data")
var ErrConflict = errors.New("another player updated this save")
var activityKey = regexp.MustCompile(`^[0-9a-f]{64}(:[a-z0-9][a-z0-9._-]{0,63})?$`)
var validID = regexp.MustCompile(`^[a-f0-9]{64}$`)

// RecordPlayback saves cumulative session reports without counting repeated
// heartbeats twice. The session key is scoped to the authenticated player by
// the API, and survives server restarts in history.json.
func (l *Library) RecordPlayback(game, session string, seconds int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !validID.MatchString(game) || !validID.MatchString(session) ||
		seconds < 0 || seconds > 31*86400 {
		return ErrInvalid
	}
	if l.idx == nil || l.idx.games[game] == nil {
		return nil
	}
	file := filepath.Join(l.dir, "history.json")
	h := History{Activities: map[string]Activity{}}
	if data, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(data, &h) != nil || h.Activities == nil {
			return ErrInvalid
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if h.Playback == nil {
		h.Playback = map[string]int64{}
	}
	previous, known := h.Playback[session]
	if known && seconds <= previous {
		return nil
	}
	if !known {
		h.PlayOrder = append(h.PlayOrder, session)
	}
	h.Playback[session] = seconds
	if len(h.PlayOrder) > 4096 {
		for _, old := range h.PlayOrder[:len(h.PlayOrder)-4096] {
			delete(h.Playback, old)
		}
		h.PlayOrder = h.PlayOrder[len(h.PlayOrder)-4096:]
	}
	a := h.Activities[game]
	a.Seconds += seconds - previous
	a.Recent = time.Now().UnixMilli()
	h.Activities[game] = a
	return store(file, h)
}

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
