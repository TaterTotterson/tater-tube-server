package gamelibrary

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// This cache can always be rebuilt. Keep paths relative to the configured
// roots and never serialize open files, locks, or live packing/cover jobs.
const snapshotName = "catalog.json.gz"
const snapshotVersion = 3

type cachedPak struct {
	Rel           string
	Bytes, Stored int64
}

type cachedEntry struct {
	Rel  string
	BIOS bool
	File File
}

type catalogSnapshot struct {
	Version                                 int
	SettingsHash, Revision, PackingRevision string
	Scanned                                 time.Time
	Skipped, Archives                       int
	Folders                                 []Folder
	Catalog                                 Catalog
	Files                                   []cachedEntry
	Paks                                    map[string]cachedPak
	Imports                                 map[string]managedGame
}

func settingsHash(cfg Settings) string {
	b, _ := json.Marshal(cfg)
	return hash(string(b))
}

// Encode while readers and user requests can still use the previous index.
// Publish only after the scan has won the commit check in the library.
func (idx *Index) prepareCatalog() []byte {
	if idx.Settings.Root == "" {
		return nil
	}
	s := catalogSnapshot{
		Version: snapshotVersion, SettingsHash: settingsHash(idx.Settings),
		Revision: idx.Revision, PackingRevision: idx.managed.revision,
		Scanned: idx.Scanned, Skipped: idx.Skipped, Archives: idx.Archives,
		Folders: idx.Folders, Catalog: idx.Catalog,
		Files: make([]cachedEntry, 0, len(idx.files)), Paks: make(map[string]cachedPak, len(idx.packed)),
	}
	for _, e := range idx.files {
		s.Files = append(s.Files, cachedEntry{e.rel, e.root == idx.Settings.BIOS, e.file})
	}
	for rel, a := range idx.packed {
		s.Paks[rel] = cachedPak{a.Rel, a.Metadata.SourceBytes, a.Source.Size()}
	}
	for id, r := range idx.managed.records {
		if r.derived && !r.unavailable {
			if s.Imports == nil {
				s.Imports = map[string]managedGame{}
			}
			s.Imports[id] = r
		}
	}
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err := json.NewEncoder(z).Encode(s); err != nil {
		return nil
	}
	if err := z.Close(); err != nil {
		return nil
	}
	return b.Bytes()
}

func (idx *Index) saveCatalog(dir string, data []byte) {
	file := filepath.Join(dir, snapshotName)
	var err error
	switch {
	case idx.Settings.Root == "":
		err = os.Remove(file)
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
	case len(data) == 0:
		err = errors.New("could not encode game catalog")
	default:
		err = write(file, data)
	}
	if err != nil {
		slog.Warn("Could not save game catalog for next launch", "error", err)
	}
}

// Read only the local data directory. The NAS may still be mounting. No
// snapshot ever starts an automatic job or advances watch observations.
func loadCatalog(dir string, cfg Settings) *Index {
	f, err := os.Open(filepath.Join(dir, snapshotName))
	if err != nil {
		return nil
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	defer z.Close()
	dec := json.NewDecoder(z)
	var s catalogSnapshot
	// Read through EOF to verify the gzip checksum and reject trailing data.
	if dec.Decode(&s) != nil || dec.Decode(new(any)) != io.EOF || s.Version != snapshotVersion ||
		s.SettingsHash != settingsHash(cfg) || s.Scanned.IsZero() {
		return nil
	}
	idx := &Index{
		Settings: cfg, Revision: s.Revision, Scanned: s.Scanned, Skipped: s.Skipped,
		Archives: s.Archives, Folders: s.Folders, Catalog: s.Catalog, cachedPaks: s.Paks,
		files: make(map[string]entry, len(s.Files)), games: make(map[string]*Game, len(s.Catalog.Games)),
		covers: map[string]coverSource{},
	}
	for _, e := range s.Files {
		root := cfg.Root
		if e.BIOS {
			root = cfg.BIOS
		}
		if root == "" || !safe(e.Rel) || e.File.ID != hash(root+"\x00"+e.Rel) {
			return nil
		}
		idx.files[e.File.ID] = entry{root, e.Rel, e.File}
	}
	for rel, a := range s.Paks {
		if !safe(rel) || !safe(a.Rel) || ext(a.Rel) != "tpak" || path.Dir(rel) != path.Dir(a.Rel) {
			return nil
		}
	}
	for i := range idx.Catalog.Games {
		g := &idx.Catalog.Games[i]
		if len(g.Files) == 0 {
			return nil
		}
		for _, f := range g.Files {
			if idx.files[f.ID].root != cfg.Root {
				return nil
			}
		}
		idx.games[g.ID] = g
		if strings.HasSuffix(g.Art, "-"+libretroCoverVersion) || strings.HasSuffix(g.Art, "-"+xbox360CoverVersion) || strings.HasSuffix(g.Art, "-"+switchCoverVersion) || strings.HasSuffix(g.Art, "-"+xboxCoverVersion) || strings.HasSuffix(g.Art, "-"+threeDSCoverVersion) || strings.HasSuffix(g.Art, "-"+gameTDBCoverVersion) {
			rel := idx.files[g.Files[0].ID].rel
			systemDir := path.Dir(rel)
			if g.Folder != "" {
				systemDir = strings.TrimSuffix(systemDir, "/"+g.Folder)
				if systemDir == g.Folder && path.Dir(rel) == g.Folder {
					systemDir = "."
				}
			}
			idx.onlineCover(g, systemDir, rel)
		} else if g.Art != "" {
			idx.artwork.stats.Local++
		}
	}
	// Read backup history from its authoritative store. A job interrupted
	// between changing originals and publishing a new scan invalidates this copy.
	if idx.readRecords(context.Background(), dir, nil, s.Imports) != nil || idx.managed.revision != s.PackingRevision {
		return nil
	}
	idx.libraryFiles, idx.libraryBytes = idx.libraryStorageTotals()
	return idx
}
