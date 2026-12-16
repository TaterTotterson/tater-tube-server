// Package gamelibrary indexes ROM trees for paired players.
package gamelibrary

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Settings struct {
	OnlineCovers bool              `json:"onlineCovers"`
	SaveCovers   bool              `json:"saveCovers"`
	Root         string            `json:"root"`
	BIOS         string            `json:"bios"`
	Mappings     map[string]string `json:"mappings"`
	Automatic    bool              `json:"automatic"`
}
type Folder struct {
	Path  string `json:"path"`
	Match string `json:"match"`
	Count int    `json:"count"`
}
type File struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Version string `json:"version"`
}
type Game struct {
	ID          string `json:"id"`
	System      string `json:"system"`
	Folder      string `json:"folder,omitempty"`
	Title       string `json:"title"`
	Genre       string `json:"genre,omitempty"`
	Year        string `json:"year,omitempty"`
	Description string `json:"description,omitempty"`
	Art         string `json:"art,omitempty"`
	Files       []File `json:"files"`
}
type Catalog struct {
	Games []Game            `json:"games"`
	BIOS  map[string][]File `json:"bios"`
}
type entry struct {
	root, rel string
	file      File
}
type Index struct {
	covers   map[string]coverSource
	Revision string
	Settings Settings
	Folders  []Folder
	Catalog  Catalog
	Scanned  time.Time
	Skipped  int
	files    map[string]entry
	games    map[string]bool
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func norm(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
func lookup(name string) *System {
	key := norm(name)
	for i, s := range Systems {
		if key == norm(s.ID) || key == norm(s.Label) {
			return &Systems[i]
		}
		for _, a := range s.aliases {
			if key == norm(a) {
				return &Systems[i]
			}
		}
	}
	return nil
}
func ext(name string) string { return strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".") }
func safe(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\:\"") && !strings.ContainsFunc(name, unicode.IsControl)
}
func version(fi fs.FileInfo) string { return fmt.Sprintf("%x-%x", fi.ModTime().UnixNano(), fi.Size()) }
func (idx *Index) add(root, rel, name string, info fs.FileInfo) File {
	f := File{hash(root + "\x00" + rel), name, info.Size(), version(info)}
	idx.files[f.ID] = entry{root, rel, f}
	return f
}

// Only opaque IDs in the last successful scan may be opened. Re-check the
// root boundary at open time even if the library has changed since scanning.
func (idx *Index) Open(id string) (*os.File, File, error) {
	e, ok := idx.files[id]
	if !ok {
		return nil, File{}, fs.ErrNotExist
	}
	f, err := os.OpenInRoot(e.root, e.rel)
	if err != nil {
		return nil, File{}, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || version(info) != e.file.Version {
		f.Close()
		return nil, File{}, fs.ErrNotExist
	}
	return f, e.file, nil
}

type metadata struct {
	Path        string `xml:"path"`
	Name        string `xml:"name"`
	Genre       string `xml:"genre"`
	Date        string `xml:"releasedate"`
	Description string `xml:"desc"`
	Image       string `xml:"image"`
}

func readMetadata(root *os.Root, rel string, dest map[string]metadata) {
	file, err := root.Open(rel)
	if err != nil {
		return
	}
	defer file.Close()
	var list struct {
		Games []metadata `xml:"game"`
	}
	if xml.NewDecoder(io.LimitReader(file, 32<<20)).Decode(&list) != nil {
		return
	}
	for _, m := range list.Games {
		if !safe(strings.TrimPrefix(m.Path, "./")) {
			continue
		}
		if m.Image != "" {
			m.Image = path.Join(path.Dir(rel), m.Image)
		}
		dest[path.Join(path.Dir(rel), m.Path)] = m
	}
}

var yearPattern = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
var tags = regexp.MustCompile(`\s*[\[(][^()\[\]]*[\])]`)

func short(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), n)])
}
func (idx *Index) describe(game *Game, systemDir, rel string, m metadata, images map[string]fs.FileInfo) {
	base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	game.Title = short(m.Name, 220)
	if game.Title == "" {
		game.Title = strings.TrimSpace(tags.ReplaceAllString(base, ""))
		if game.Title == "" {
			game.Title = base
		}
	}
	game.Year = yearPattern.FindString(base)
	if year := short(m.Date, 4); yearPattern.MatchString(year) {
		game.Year = year
	}
	game.Genre = short(m.Genre, 80)
	game.Description = short(m.Description, 600)
	dir := path.Dir(rel)
	choices := []string{m.Image}
	for _, pattern := range []string{base, "images/" + base + "-image", "images/" + base, "media/box2dfront/" + base, "boxart/" + base, "covers/" + base} {
		for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp"} {
			choices = append(choices, path.Join(dir, pattern+suffix))
		}
	}
	// User-supplied artwork always wins, even if it arrived after a download.
	choices = append(choices, coverPath(systemDir, rel))
	for _, image := range choices {
		if fi := images[image]; fi != nil && fi.Size() <= 8<<20 {
			f := idx.add(idx.Settings.Root, image, path.Base(image), fi)
			game.Art = f.ID + "-" + f.Version
			break
		}
	}
}

var cueTrack = regexp.MustCompile(`(?i)^\s*FILE\s+(?:"([^"]+)"|(\S+))`)

// Keep the relative layout of playlists and CUE tracks. Never follow a
// reference outside the game's own directory or into an ignored folder.
func bundle(root *os.Root, rel string, available map[string]fs.FileInfo) ([]string, error) {
	dir := path.Dir(rel)
	result := []string{rel}
	seen := map[string]bool{rel: true}
	for i := 0; i < len(result); i++ {
		file := result[i]
		kind := ext(file)
		if kind != "m3u" && kind != "cue" {
			continue
		}
		if available[file].Size() > 1<<20 {
			return nil, errors.New("descriptor too large")
		}
		f, err := root.Open(file)
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
		for scanner.Scan() {
			line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if kind == "cue" {
				m := cueTrack.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				line = m[1] + m[2]
			}
			name := strings.TrimPrefix(line, "./")
			ref := path.Join(path.Dir(file), name)
			if !safe(name) || available[ref] == nil || !slices.Contains([]string{"cue", "chd", "bin", "wav", "ogg", "flac", "mp3", "iso", "pbp", "img", "raw", "ape"}, ext(ref)) || len(result) > 256 || (dir != "." && !strings.HasPrefix(ref, dir+"/")) {
				f.Close()
				return nil, errors.New("missing or invalid track")
			}
			if !seen[ref] {
				seen[ref] = true
				result = append(result, ref)
			}
		}
		f.Close()
		if scanner.Err() != nil {
			return nil, scanner.Err()
		}
	}
	return result, nil
}

func Scan(cfg Settings) (*Index, error) {
	return scan(cfg, func() error { return nil })
}

func scan(cfg Settings, checkpoint func() error) (*Index, error) {
	if err := checkpoint(); err != nil {
		return nil, err
	}
	idx := &Index{Settings: cfg, covers: map[string]coverSource{}, files: map[string]entry{}, games: map[string]bool{}, Folders: []Folder{}, Catalog: Catalog{Games: []Game{}, BIOS: map[string][]File{}}}
	if cfg.Root == "" {
		return idx, nil
	}
	cfg.Root = filepath.Clean(cfg.Root)
	idx.Settings.Root = cfg.Root
	if !filepath.IsAbs(cfg.Root) || filepath.Clean(cfg.Root) == "/" {
		return nil, errors.New("choose an absolute ROM directory")
	}
	root, err := os.OpenRoot(cfg.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, id := range cfg.Mappings {
		if id != "ignore" && id != "" && (lookup(id) == nil || lookup(id).ID != id) {
			return nil, errors.New("invalid game system")
		}
	}
	folders := map[string]*Folder{}
	info := map[string]fs.FileInfo{}
	images := map[string]fs.FileInfo{}
	meta := map[string]metadata{}
	var candidates []string
	parents := map[string]string{}
	known := map[string]bool{}
	for _, s := range Systems {
		for _, x := range s.extensions {
			known[x] = true
		}
	}
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err := checkpoint(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if rel != "." && (strings.HasPrefix(d.Name(), ".") || !safe(rel)) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			key := parents[path.Dir(rel)]
			name := d.Name()
			if rel == "." {
				name = filepath.Base(cfg.Root)
			}
			system := lookup(name)
			_, manual := cfg.Mappings[rel]
			ignored := strings.EqualFold(name, "bios") || strings.EqualFold(name, "saves") || strings.EqualFold(name, "states")
			if key == "" || manual || system != nil || ignored {
				key = rel
			}
			parents[rel] = key
			if key == rel {
				row := &Folder{Path: rel}
				if system != nil {
					row.Match = system.ID
				} else if ignored {
					row.Match = "ignore"
				}
				folders[rel] = row
				if cfg.Mappings[rel] == "ignore" || (ignored && !manual) {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() == 0 {
			return nil
		}
		if d.Name() == "gamelist.xml" {
			readMetadata(root, rel, meta)
			return nil
		}
		x := ext(rel)
		if slices.Contains([]string{"png", "jpg", "jpeg", "webp"}, x) {
			images[rel] = fi
			return nil
		}
		if known[x] || slices.Contains([]string{"wav", "ogg", "flac", "mp3", "img", "raw", "ape"}, x) {
			info[rel] = fi
		}
		if !known[x] {
			return nil
		}
		dir := path.Dir(rel)
		key := parents[dir]
		if key == "." && folders[key].Match == "" && cfg.Mappings[key] == "" {
			key = dir
		}
		if folders[key] == nil {
			folders[key] = &Folder{Path: key}
		}
		folders[key].Count++
		parents[dir] = key
		candidates = append(candidates, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Unique file types can identify a custom folder. ZIP, BIN and other
	// ambiguous formats alone never select a system.
	possible := map[string]map[string]bool{}
	for _, rel := range candidates {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		key := parents[path.Dir(rel)]
		if folders[key].Match != "" {
			continue
		}
		if possible[key] == nil {
			possible[key] = map[string]bool{}
			for _, s := range Systems {
				possible[key][s.ID] = true
			}
		}
		for _, s := range Systems {
			if !slices.Contains(s.extensions, ext(rel)) {
				delete(possible[key], s.ID)
			}
		}
	}
	for key, set := range possible {
		if len(set) == 1 {
			for id := range set {
				folders[key].Match = id
			}
		}
	}
	for _, row := range folders {
		if row.Count > 0 || row.Match != "" || cfg.Mappings[row.Path] != "" {
			idx.Folders = append(idx.Folders, *row)
		}
	}
	sort.Slice(idx.Folders, func(i, j int) bool { return idx.Folders[i].Path < idx.Folders[j].Path })
	tracks := map[string]bool{}
	for _, rel := range candidates {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		key := parents[path.Dir(rel)]
		id := cfg.Mappings[key]
		if id == "" {
			id = folders[key].Match
		}
		system := lookup(id)
		if system == nil || !slices.Contains(system.extensions, ext(rel)) {
			idx.Skipped++
			continue
		}
		group, err := bundle(root, rel, info)
		if err != nil {
			idx.Skipped++
			continue
		}
		folder := path.Dir(rel)
		if key != "." {
			folder = strings.TrimPrefix(strings.TrimPrefix(folder, key), "/")
		}
		if folder == "." {
			folder = ""
		}
		game := Game{ID: hash(cfg.Root + "\x00" + id + "\x00" + rel), System: id, Folder: folder}
		idx.describe(&game, key, rel, meta[rel], images)
		for _, file := range group {
			if file != rel {
				tracks[file] = true
			}
			name := strings.TrimPrefix(file, path.Dir(rel)+"/")
			game.Files = append(game.Files, idx.add(cfg.Root, file, name, info[file]))
		}
		idx.Catalog.Games = append(idx.Catalog.Games, game)
	}
	idx.Catalog.Games = slices.DeleteFunc(idx.Catalog.Games, func(g Game) bool { return tracks[idx.files[g.Files[0].ID].rel] })
	for i := range idx.Catalog.Games {
		g := &idx.Catalog.Games[i]
		idx.games[g.ID] = true
		if cfg.OnlineCovers && g.Art == "" {
			rel := idx.files[g.Files[0].ID].rel
			idx.onlineCover(g, parents[path.Dir(rel)], rel)
		}
	}
	if cfg.BIOS != "" {
		if !filepath.IsAbs(cfg.BIOS) || filepath.Clean(cfg.BIOS) == "/" || filepath.Clean(cfg.BIOS) == filepath.Clean(cfg.Root) {
			return nil, errors.New("choose a separate BIOS folder")
		}
		b, err := os.OpenRoot(cfg.BIOS)
		if err != nil {
			return nil, err
		}
		defer b.Close()
		err = fs.WalkDir(b.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
			if err := checkpoint(); err != nil {
				return err
			}
			if err != nil {
				return err
			}
			if d.IsDir() || !safe(rel) || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			id := "shared"
			name := rel
			if first, rest, ok := strings.Cut(rel, "/"); ok {
				if s := lookup(first); s != nil {
					id = s.ID
					name = rest
				}
			}
			if !slices.Contains([]string{"bin", "rom", "img", "bios", "zip", "pce", "dat", "fw", "nds", "sys"}, ext(name)) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if fi.Size() > 0 && fi.Size() <= 64<<20 {
				idx.Catalog.BIOS[id] = append(idx.Catalog.BIOS[id], idx.add(cfg.BIOS, rel, name, fi))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	idx.Scanned = time.Now().UTC()
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(idx.Catalog); err != nil {
		return nil, err
	}
	idx.Revision = hex.EncodeToString(h.Sum(nil))
	return idx, nil
}
