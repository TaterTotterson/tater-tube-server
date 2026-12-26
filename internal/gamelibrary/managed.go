package gamelibrary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
)

// A manager belongs to one immutable catalog. Only publish a new snapshot
// after updating its records. Never return library paths to player clients.
type management struct {
	records  map[string]managedGame
	summary  []SystemStorage
	revision string
	// Readers can keep using the current catalog throughout a long batch.
	moves sync.Map // file ID -> downloadSource
	dirty atomic.Bool
}

type SystemStorage struct {
	System        string `json:"system"`
	Games         int    `json:"games"`
	Eligible      int    `json:"eligible"`
	Packed        int    `json:"packed"`
	Original      int64  `json:"original"`
	Compressed    int64  `json:"compressed"`
	BackupBytes   int64  `json:"backupBytes"`
	Backups       int    `json:"backups"`
	Managed       int    `json:"managed"`
	LifetimeSaved int64  `json:"lifetimeSaved"`
	Restores      int    `json:"restores"`
}

type managedGame struct {
	ID, System, Archive, Title      string
	Members                         []taterpak.Member
	Sources                         []taterpak.Member `json:",omitempty"` // Original files when the archive expands a container.
	Backup, Restored                bool
	Original, Stored, LifetimeSaved int64
	Restores                        int
	derived, unavailable            bool     // scan state, never written to history
	BackupVersion                   string   `json:",omitempty"`
	GoDArchives                     []string `json:",omitempty"` // One archive per GoD member, in package order.
	SourceISO                       string   `json:",omitempty"`
	SourceISOVersion                string   `json:",omitempty"`
}

type ManagedItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Region    string `json:"region,omitempty"`
	Name      string `json:"name"`
	Files     int    `json:"files"`
	Packed    bool   `json:"packed"`
	Eligible  bool   `json:"eligible"`
	Converted bool   `json:"converted,omitempty"`
	Backup    bool   `json:"backup"`
	Original  int64  `json:"original"`
	Stored    int64  `json:"stored"`
}

func (r managedGame) expandedCHD() bool {
	return len(r.Sources) == 1 && ext(r.Sources[0].Name) == "chd"
}

// Pre-extracted CHD members use the ordinary TPAK index. The managed
// record holds the original CHD's size and digest for savings and restore.
func (r managedGame) archiveSourceBytes() int64 {
	if !r.expandedCHD() {
		return r.Original
	}
	var restored int64
	for _, m := range r.Members {
		restored += m.Size
	}
	return restored
}

func (idx *Index) recordDir(dir string) string {
	return filepath.Join(dir, "taterpak", hash(idx.Settings.Root))
}

func (idx *Index) readRecords(ctx context.Context, dir string, previous *Index, imports map[string]managedGame) error {
	m := &management{records: map[string]managedGame{}}
	idx.managed = m
	if previous != nil && previous.managed != nil && !previous.managed.dirty.Load() && previous.Settings.Root == idx.Settings.Root {
		m.records = maps.Clone(previous.managed.records)
	} else if idx.Settings.Root != "" {
		folder := idx.recordDir(dir)
		names, err := os.ReadDir(folder)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, n := range names {
			if !strings.HasSuffix(n.Name(), ".json") || !n.Type().IsRegular() {
				continue
			}
			var rec managedGame
			b, err := os.ReadFile(filepath.Join(folder, n.Name()))
			if err != nil || json.Unmarshal(b, &rec) != nil || !validID.MatchString(rec.ID) || n.Name() != rec.ID+".json" {
				return errors.New("could not load TaterPak history, records left untouched")
			}
			m.records[rec.ID] = rec
		}
	}
	if idx.cachedPaks != nil {
		for id, r := range m.records {
			if r.Restored {
				continue
			}
			g := idx.games[id]
			r.unavailable = g == nil || idx.cachedPaks[idx.files[g.Files[0].ID].rel].Rel != r.Archive ||
				(len(r.GoDArchives) > 0 && !idx.packedGoD(*g))
			m.records[id] = r
		}
		for id, rec := range imports {
			if _, exists := m.records[id]; !exists && idx.games[id] != nil && id == rec.ID {
				rec.derived = true
				m.records[id] = rec
			}
		}
	} else if err := idx.discover(ctx); err != nil {
		return err
	}
	idx.summarize()
	return nil
}

func (idx *Index) manageable(g Game) []string {
	if g.System == "xbox360" {
		if len(g.Files) == 1 && ext(g.Files[0].Name) == "iso" && !idx.IsPacked(g.Files[0].ID) &&
			!idx.convertedISO(idx.files[g.Files[0].ID].rel) && taterpak.Xbox360ConverterAvailable() {
			return []string{idx.files[g.Files[0].ID].rel}
		}
		return idx.goDPackFiles(g)
	}
	files := idx.packFiles(g)
	if len(files) == 0 {
		return nil
	}
	if (ext(files[0]) == "nsz" || ext(files[0]) == "xcz") && g.System != "switch" {
		return nil
	}
	if ext(files[0]) == "cso" && g.System != "xbox" {
		return nil
	}
	if ext(files[0]) == "chd" && chdOutput(g.System) == "" {
		return nil
	}
	switch ext(files[0]) {
	case "zip", "7z", "gz", "lha", "lz", "rvz", "nkit", "pbp", "daz", "adz", "dms", "hdz":
		return nil
	}
	return files
}

func (idx *Index) summarize() {
	stats := map[string]*SystemStorage{}
	row := func(id string) *SystemStorage {
		if stats[id] == nil {
			stats[id] = &SystemStorage{System: id}
		}
		return stats[id]
	}
	for _, g := range idx.Catalog.Games {
		s := row(g.System)
		s.Games++
		if len(idx.manageable(g)) > 0 {
			s.Eligible++
		}
		rel := idx.files[g.Files[0].ID].rel
		r := idx.managed.records[g.ID]
		var original, compressed int64
		if len(r.GoDArchives) > 0 && !r.Restored && !r.unavailable {
			original, compressed = r.Original, r.Stored
		} else if a := idx.packed[rel]; a != nil {
			original, compressed = a.Metadata.SourceBytes, a.Source.Size()
		} else if a, ok := idx.cachedPaks[rel]; ok {
			original, compressed = a.Bytes, a.Stored
		}
		if compressed > 0 {
			s.Packed++
			if r.expandedCHD() && !r.Restored && !r.unavailable &&
				r.Stored == compressed && r.archiveSourceBytes() == original {
				original = r.Original
			}
			s.Original += original
			s.Compressed += compressed
		}
	}
	for _, r := range idx.managed.records {
		s := row(r.System)
		s.LifetimeSaved += r.LifetimeSaved
		s.Restores += r.Restores
		if !r.Restored && !r.unavailable {
			s.Managed++
			if r.Backup {
				s.Backups++
				s.BackupBytes += r.Original
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(stats)) {
		idx.managed.summary = append(idx.managed.summary, *stats[id])
	}
	// Identical periodic scans should leave an open confirmation valid.
	// Backup deletion changes storage without changing the player catalog.
	summary, _ := json.Marshal(idx.managed.summary)
	idx.managed.revision = hash(idx.Settings.Root + "\x00" + idx.Revision + string(summary))
}

func (idx *Index) ManagedItems(system string) []ManagedItem {
	items := []ManagedItem{}
	if idx == nil || idx.managed == nil {
		return items
	}
	for _, g := range idx.Catalog.Games {
		if g.System != system || len(g.Files) == 0 {
			continue
		}
		item := ManagedItem{ID: g.ID, Title: g.Title, Region: g.Region, Name: g.Files[0].Name, Files: len(g.Files)}
		if r, ok := idx.managed.records[g.ID]; ok && !r.Restored && !r.unavailable && idx.IsPacked(g.Files[0].ID) {
			item.Packed, item.Backup = true, r.Backup
			item.Original, item.Stored = r.Original, r.Stored
		} else {
			item.Eligible = len(idx.manageable(g)) > 0
			if g.System == "xbox360" && len(g.Files) == 1 && ext(g.Files[0].Name) == "iso" {
				item.Converted = idx.convertedISO(idx.files[g.Files[0].ID].rel)
			}
			for _, f := range g.Files {
				item.Original += f.Size
			}
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b ManagedItem) int { return strings.Compare(a.Title, b.Title) })
	return items
}

type ManagementRequest struct {
	Action          string `json:"action"`
	System          string `json:"system"`
	ID              string `json:"id"`
	Revision        string `json:"revision"`
	DeleteOriginals bool   `json:"deleteOriginals"`
	BackupsOnly     bool   `json:"backupsOnly"`
}

// Validate the confirmed snapshot and create the job under the same lock.
func (l *Library) Manage(ctx context.Context, dir string, req ManagementRequest) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	idx := l.idx
	if l.saving() || l.packing.Running {
		return errors.New("a settings save or packing job is already running")
	}
	if l.dir != dir || idx == nil || idx.managed == nil || idx.managed.dirty.Load() || idx.Settings.Root == "" || idx.Settings.TaterPak.Disabled || !taterpak.Available() {
		return errors.New("enable TaterPak and scan a writable ROM library first")
	}
	if req.Revision == "" || req.Revision != idx.managed.revision {
		return errors.New("the game library changed. Review the updated list and confirm again")
	}
	action, system, id := req.Action, req.System, req.ID
	if system == "" || (id != "" && !validID.MatchString(id)) {
		return fs.ErrInvalid
	}
	selected := func(game, sys string) bool { return (id == "" || game == id) && (system == "*" || system == sys) }
	var ids []string
	needsSwitchKeys := false
	switch action {
	case "manage":
		// Refuse a stale dashboard confirmation if another session changed
		// what will happen to the originals.
		if req.DeleteOriginals != idx.Settings.TaterPak.DeleteOriginals {
			return errors.New("backup settings changed, refresh and confirm again")
		}
		for _, g := range idx.Catalog.Games {
			if !selected(g.ID, g.System) {
				continue
			}
			if files := idx.manageable(g); len(files) > 0 {
				ids = append(ids, g.ID)
				needsSwitchKeys = needsSwitchKeys || slices.ContainsFunc(files, taterpak.IsSwitchPackage)
			}
		}
	case "restore", "discard":
		requiresBackup := action == "discard" || req.BackupsOnly
		for _, r := range idx.managed.records {
			if selected(r.ID, r.System) && !r.Restored && !r.unavailable && (!requiresBackup || r.Backup) {
				ids = append(ids, r.ID)
			}
		}
		slices.Sort(ids)
	default:
		return fs.ErrInvalid
	}
	if len(ids) == 0 {
		return errors.New("no matching games to process")
	}
	if needsSwitchKeys {
		if _, err := resolveSwitchKeys(dir); err != nil {
			return err
		}
	}
	l.stopRefresh()
	l.beginManaged(ctx, dir, action, system, ids)
	return nil
}

// Called with l.mu held. One worker serializes jobs that change the library.
func (l *Library) beginManaged(parent context.Context, dir, action, system string, ids []string) {
	ctx, cancel := context.WithCancel(parent)
	l.stopPack = cancel
	idx := l.idx
	mode, _ := idx.Settings.TaterPak.PackingProfile(system)
	p := Packing{Operation: action, System: system, Running: true, Total: len(ids), Mode: mode}
	l.packing = p
	go l.manage(ctx, parent, dir, idx, ids, p)
}

func (l *Library) manage(ctx, parent context.Context, dir string, idx *Index, ids []string, p Packing) {
	publish := func() { l.mu.Lock(); l.packing = p; l.mu.Unlock() }
	records := maps.Clone(idx.managed.records)
	reuse := maps.Clone(idx.dirs)
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		recordID := id
		g := idx.games[id]
		if g != nil && p.Operation != "restore" && p.Operation != "discard" {
			if files := idx.manageable(*g); len(files) > 0 {
				output := outputMembers(g.System, files)[0]
				if output != files[0] {
					recordID = hash(idx.Settings.Root + "\x00" + g.System + "\x00" + output)
				}
			}
		}
		rec := records[recordID]
		if g != nil {
			p.Current = g.Title
			p.Mode, _ = idx.Settings.TaterPak.PackingProfile(g.System)
			for _, file := range g.Files {
				delete(reuse, path.Dir(idx.files[file.ID].rel))
			}
		} else {
			p.Current = rec.Title
		}
		if rec.Archive != "" {
			delete(reuse, path.Dir(rec.Archive))
		}
		publish()
		save := func(next managedGame) error {
			next.derived = false
			if next.ID != recordID && !(g != nil && g.System == "xbox360" &&
				len(g.Files) == 1 && ext(g.Files[0].Name) == "iso") {
				return fs.ErrInvalid
			}
			recordID = next.ID
			if err := store(filepath.Join(idx.recordDir(dir), recordID+".json"), next); err != nil {
				return err
			}
			records[recordID] = next
			idx.managed.dirty.Store(true)
			return nil
		}
		var err error
		if p.Operation == "restore" || p.Operation == "discard" {
			err = idx.recoverGame(ctx, dir, rec, p.Operation == "restore", save)
		} else {
			err = idx.convert(ctx, dir, *g, rec, save, func(progress taterpak.PackProgress) {
				p.Progress = &progress
				publish()
			})
			rec = records[recordID]
		}
		switch {
		case err == nil:
			p.Packed++
			p.SourceBytes += rec.Original
			p.PackedBytes += rec.Stored
		case ctx.Err() != nil:
		case errors.Is(err, taterpak.ErrCHDLayout):
			p.Skipped++
			p.Warning = "Skipped CHDs with an unsupported disc layout."
		case errors.Is(err, errUnchanged):
			p.Skipped++
		default:
			p.Failed++
			p.Failure = fmt.Sprintf("%s — %v", p.Current, err)
		}
		p.Current, p.Progress = "", nil
		publish()
	}
	// Even a canceled batch may have finished games. Refresh before accepting
	// another job so the player sees the correct paths, sizes and save IDs.
	p.Canceled = ctx.Err() != nil
	p.Current = ""
	p.Refreshing = true
	publish()
	// Rebuild the affected folders, without another walk of unrelated
	// systems. A startup catalog without an in-memory baseline needs a full scan.
	next, err := scanTree(parent, idx.Settings, parent.Err, idx, reuse)
	if err == nil {
		next.managed = &management{records: records}
		next.summarize()
		next.saveCatalog(dir, next.prepareCatalog())
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.finishedScan(reuse != nil)
	if err != nil {
		l.failure = err.Error()
	} else {
		l.idx = next
		l.failure = ""
	}
	p.Running = false
	p.Refreshing = false
	l.packing = p
	l.stopPack()
	l.stopPack = nil
}

func targetName(rel string) string { return strings.TrimSuffix(rel, path.Ext(rel)) + ".tpak" }

// Rebuild actionable records from the current scan. Only a local management
// action writes history. A library of archives can be scanned read-only.
func (idx *Index) discover(ctx context.Context) error {
	records := idx.managed.records
	byArchive := map[string]string{}
	for id, r := range records {
		if !r.Restored {
			r.unavailable = true
			records[id] = r
			byArchive[r.Archive] = id
		}
	}
	var backups *os.Root
	if len(idx.packed) > 0 {
		root, err := os.OpenRoot(idx.Settings.Root)
		if err != nil {
			return err
		}
		if st, e := root.Lstat(backupDir); e == nil && st.IsDir() {
			backups, _ = root.OpenRoot(backupDir)
		}
		root.Close()
		if backups != nil {
			defer backups.Close()
		}
	}
	for _, g := range idx.Catalog.Games {
		if err := ctx.Err(); err != nil {
			return err
		}
		a := idx.packed[idx.files[g.Files[0].ID].rel]
		if a == nil {
			continue
		}
		if idx.Xbox360GoD(g.ID) != nil {
			if idx.packedGoD(g) {
				rec := idx.discoverGoD(g, records[g.ID])
				rec.Backup, rec.BackupVersion = verifyBackups(ctx, backups, rec)
				records[g.ID] = rec
			}
			continue
		}
		r, known := records[g.ID]
		same := known && !r.Restored && slices.Equal(a.Members, r.Members)
		recordedCHD := r.expandedCHD() && same && r.Archive == a.Rel &&
			r.Stored == a.Source.Size() && r.archiveSourceBytes() == a.Metadata.SourceBytes
		if r.expandedCHD() && !recordedCHD {
			r.Sources = nil
		}
		if !same {
			// A manual system reassignment changes the local game ID. Do
			// not count the same archive's savings twice on this server.
			other, found := byArchive[a.Rel]
			if !found || other == g.ID || records[other].derived || !slices.Equal(records[other].Members, a.Members) {
				r.LifetimeSaved += a.Metadata.SourceBytes - a.Source.Size()
			}
			r.BackupVersion = ""
		}
		if !same || a.Rel != r.Archive || a.Source.Size() != r.Stored {
			r.derived = true
		}
		r.ID, r.Title, r.System = g.ID, g.Title, g.System
		r.Archive, r.Members = a.Rel, a.Members
		if !recordedCHD {
			r.Original = a.Metadata.SourceBytes
		}
		r.Stored = a.Source.Size()
		r.Restored, r.unavailable = false, false
		r.Backup, r.BackupVersion = verifyBackups(ctx, backups, r)
		records[g.ID] = r
	}
	for id, r := range records {
		if r.unavailable && r.derived {
			delete(records, id)
		}
	}
	return ctx.Err()
}

// Never treat an unrelated or partial backup as disposable. Hash new and
// changed files once, then check again before any restore or deletion.
func verifyBackups(ctx context.Context, backups *os.Root, r managedGame) (bool, string) {
	if backups == nil {
		return false, ""
	}
	tx := change{root: backups}
	var stamp string
	members := sourceMembers(r)
	for _, m := range members {
		name := r.memberPath(m.Name)
		fi, err := backups.Lstat(name)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != m.Size {
			return false, ""
		}
		stamp += version(fi) + ";"
	}
	if stamp != r.BackupVersion || !r.Backup {
		for _, m := range members {
			if _, err := tx.check(ctx, r.memberPath(m.Name), m); err != nil {
				return false, ""
			}
		}
	}
	return true, stamp
}
