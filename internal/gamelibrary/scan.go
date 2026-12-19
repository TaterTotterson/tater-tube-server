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
	"strconv"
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
	PixelArt    string `json:"pixelArt,omitempty"`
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
	artwork  coverTracker
	Revision string
	Settings Settings
	Folders  []Folder
	Catalog  Catalog
	Scanned  time.Time
	Skipped  int
	files    map[string]entry
	games    map[string]*Game
}

// GameInfo returns metadata for a known game without exposing the file list.
func (idx *Index) GameInfo(id string) (Game, bool) {
	if game := idx.games[id]; game != nil {
		return Game{ID: game.ID, System: game.System, Title: game.Title, Genre: game.Genre, Description: game.Description}, true
	}
	return Game{}, false
}

// GameTitle resolves an opaque player selection in this scan only.
func (idx *Index) GameTitle(id string) string {
	if game := idx.games[id]; game != nil {
		return game.Title
	}
	return ""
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

// A GDI track lists number, LBA, type, sector size, filename, byte offset.
var gdiTrack = regexp.MustCompile(`^\d+\s+\d+\s+\d+\s+\d+\s+(?:"([^"]+)"|(\S+))\s+\d+$`)

// Keep the relative layout of playlists and CUE/GDI tracks. Never follow a
// reference outside the game's own directory or into an ignored folder.
func bundle(root *os.Root, rel string, available map[string]fs.FileInfo) ([]string, error) {
	dir := path.Dir(rel)
	result := []string{rel}
	seen := map[string]bool{rel: true}
	for i := 0; i < len(result); i++ {
		file := result[i]
		kind := ext(file)
		if kind != "m3u" && kind != "cue" && kind != "gdi" {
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
		remaining := -1
		for scanner.Scan() {
			line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if kind == "gdi" {
				if remaining == -1 {
					count, err := strconv.Atoi(line)
					if err != nil || count < 1 || count > 99 {
						f.Close()
						return nil, errors.New("invalid GDI track count")
					}
					remaining = count
					continue
				}
				m := gdiTrack.FindStringSubmatch(line)
				if remaining == 0 || m == nil || !slices.Contains([]string{"bin", "raw"}, ext(m[1]+m[2])) {
					f.Close()
					return nil, errors.New("invalid GDI track")
				}
				line = m[1] + m[2]
				remaining--
			} else if kind == "cue" {
				m := cueTrack.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				line = m[1] + m[2]
			}
			name := strings.TrimPrefix(line, "./")
			ref := path.Join(path.Dir(file), name)
			if !safe(name) || available[ref] == nil || !slices.Contains([]string{"cue", "chd", "gdi", "cdi", "bin", "wav", "ogg", "flac", "mp3", "iso", "pbp", "img", "raw", "ape"}, ext(ref)) || len(result) > 256 || (dir != "." && !strings.HasPrefix(ref, dir+"/")) {
				f.Close()
				return nil, errors.New("missing or invalid track")
			}
			if !seen[ref] {
				seen[ref] = true
				result = append(result, ref)
			}
		}
		f.Close()
		if kind == "gdi" && remaining != 0 {
			return nil, errors.New("incomplete GDI")
		}
		if scanner.Err() != nil {
			return nil, scanner.Err()
		}
	}
	return result, nil
}

// Match Snes9x files by directory and ROM stem. Keep the directory case
// sensitive and use the ROM's spelling for the files staged on Linux.
type msuIndex map[string]map[string]string

func msuKey(file string) string {
	return path.Join(path.Dir(file), strings.ToLower(strings.TrimSuffix(path.Base(file), path.Ext(file))))
}

func (m msuIndex) add(rel string) {
	key, suffix := msuKey(rel), ".msu"
	if ext(rel) == "pcm" {
		i := strings.LastIndexByte(key, '-')
		if i <= strings.LastIndexByte(key, '/') || i == 0 {
			return
		}
		track, err := strconv.ParseUint(key[i+1:], 10, 16)
		if err != nil {
			return
		}
		suffix = fmt.Sprintf("-%d.pcm", track)
		key = key[:i]
	}
	if m[key] == nil {
		m[key] = map[string]string{}
	}
	// Prefer the canonical spelling if a rip also includes a zero-padded track.
	if m[key][suffix] == "" || strings.HasSuffix(rel, suffix) {
		m[key][suffix] = rel
	}
}

func (m msuIndex) companions(rel string) map[string]string {
	if !slices.Contains([]string{"sfc", "smc", "fig"}, ext(rel)) {
		return nil
	}
	files := m[msuKey(rel)]
	if files[".msu"] == "" {
		return nil
	}
	return files
}

func (idx *Index) attachMSU(game *Game, rel string, files map[string]string, info map[string]fs.FileInfo) {
	base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	// Consistent ordering keeps the catalog revision and the player's cache stable.
	suffixes := []string{".msu"}
	for suffix := range files {
		if suffix != ".msu" {
			suffixes = append(suffixes, suffix)
		}
	}
	sort.Strings(suffixes[1:])
	for _, suffix := range suffixes {
		file := files[suffix]
		game.Files = append(game.Files, idx.add(idx.Settings.Root, file, base+suffix, info[file]))
	}
}

// An extension alone only identifies a system when the match is unique.
func compatibleSystems(formats map[string]bool) []string {
	var ids []string
systems:
	for _, system := range Systems {
		// MSU-1 is identified by a named collection or a matching marker.
		// A normal SNES cartridge extension by itself is never proof.
		if system.ID == "snesmsu1" {
			continue
		}
		for format := range formats {
			if !slices.Contains(system.extensions, format) {
				continue systems
			}
		}
		ids = append(ids, system.ID)
	}
	return ids
}

func Scan(cfg Settings) (*Index, error) {
	return scan(cfg, func() error { return nil })
}

func scan(cfg Settings, checkpoint func() error) (*Index, error) {
	if err := checkpoint(); err != nil {
		return nil, err
	}
	idx := &Index{Settings: cfg, covers: map[string]coverSource{}, files: map[string]entry{}, games: map[string]*Game{}, Folders: []Folder{}, Catalog: Catalog{Games: []Game{}, BIOS: map[string][]File{}}}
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
	msu := msuIndex{}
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
		if rel != "." && (strings.HasPrefix(d.Name(), ".") || !safe(rel) || (d.IsDir() && strings.EqualFold(d.Name(), "Tater Pixel"))) {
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
			manual := cfg.Mappings[rel] != ""
			ignored := strings.EqualFold(name, "bios") || strings.EqualFold(name, "saves") || strings.EqualFold(name, "states")
			// Once a system is known, game names (including Doom and Quake)
			// are ordinary subfolders. Explicit overrides still take precedence.
			inherited := key != "" && (folders[key].Match != "" || cfg.Mappings[key] != "")
			var system *System
			if !inherited || manual {
				system = lookup(name)
			} else if cfg.Mappings[key] == "snes" || (cfg.Mappings[key] == "" && folders[key].Match == "snes") {
				// RetroNAS nests its MSU-1 collection inside Super Famicom.
				// Only a full collection name can override this inheritance.
				if child := lookup(name); child != nil && child.ID == "snesmsu1" {
					system = child
				}
			}
			if key == "" || manual || ignored || system != nil || (key == "." && !inherited) {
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
		x := ext(rel)
		// An empty .msu is a valid marker for music-only games.
		if fi.Size() == 0 && x != "msu" {
			return nil
		}
		if x == "msu" || x == "pcm" {
			info[rel] = fi
			msu.add(rel)
			return nil
		}
		if d.Name() == "gamelist.xml" {
			readMetadata(root, rel, meta)
			return nil
		}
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
		candidates = append(candidates, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// For custom names, try one mapping per top-level folder. Keep evidence
	// for its subtrees so genuinely mixed collections can still split by system.
	formats := map[string]map[string]bool{}
	for _, rel := range candidates {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		dir := path.Dir(rel)
		key := parents[dir]
		if folders[key].Match != "" {
			continue
		}
		if cfg.Mappings[key] != "" {
			dir = key
		}
		format := ext(rel)
		for {
			// The first occurrence already propagated to all ancestors.
			if formats[dir][format] {
				break
			}
			if formats[dir] == nil {
				formats[dir] = map[string]bool{}
			}
			formats[dir][format] = true
			if dir == key {
				break
			}
			dir = path.Dir(dir)
		}
	}
	possible := map[string][]string{}
	for dir, extensions := range formats {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		possible[dir] = compatibleSystems(extensions)
	}
	for dir, key := range parents {
		if folders[key].Match != "" || cfg.Mappings[key] != "" || formats[dir] == nil {
			continue
		}
		// Choose the highest compatible folder. An ambiguous group of disc
		// images or archives gets one review row, even with a folder per game.
		group := key
		if len(possible[key]) == 0 && len(possible[dir]) != 0 {
			group = dir
			for group != key && len(possible[path.Dir(group)]) > 0 {
				group = path.Dir(group)
			}
		}
		parents[dir] = group
		if folders[group] == nil {
			folders[group] = &Folder{Path: group}
		}
	}
	for _, rel := range candidates {
		row := folders[parents[path.Dir(rel)]]
		row.Count++
		if ids := possible[row.Path]; len(ids) == 1 {
			row.Match = ids[0]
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
		// Keep the original SNES activity and saves when separating an
		// existing MSU-1 game into its own collection.
		saveSystem := id
		if id == "snesmsu1" {
			saveSystem = "snes"
		}
		var companions map[string]string
		if id == "snesmsu1" || (id == "snes" && cfg.Mappings[key] == "") {
			companions = msu.companions(rel)
			if len(companions) > 0 {
				// Retro accepts up to 512 files including the cartridge.
				if len(companions) >= 512 {
					idx.Skipped++
					continue
				}
				id = "snesmsu1"
			}
		}
		game := Game{ID: hash(cfg.Root + "\x00" + saveSystem + "\x00" + rel), System: id, Folder: folder}
		idx.describe(&game, key, rel, meta[rel], images)
		for _, file := range group {
			if file != rel {
				tracks[file] = true
			}
			name := strings.TrimPrefix(file, path.Dir(rel)+"/")
			game.Files = append(game.Files, idx.add(cfg.Root, file, name, info[file]))
		}
		if len(companions) > 0 {
			idx.attachMSU(&game, rel, companions, info)
		}
		idx.Catalog.Games = append(idx.Catalog.Games, game)
	}
	idx.Catalog.Games = slices.DeleteFunc(idx.Catalog.Games, func(g Game) bool { return tracks[idx.files[g.Files[0].ID].rel] })
	for i := range idx.Catalog.Games {
		g := &idx.Catalog.Games[i]
		idx.games[g.ID] = g
		if g.Art != "" {
			idx.artwork.stats.Local++
		} else if cfg.OnlineCovers {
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
					// These cores expect a subdirectory inside the system directory.
					// Accept either BIOS/dc/file or BIOS/Dreamcast/dc/file.
					subdir := map[string]string{"dreamcast": "dc", "neogeocd": "neocd", "c64": "vice", "zxspectrum": "fuse"}[id]
					if subdir != "" {
						if prefix, tail, nested := strings.Cut(name, "/"); nested && strings.EqualFold(prefix, subdir) {
							name = tail
						}
						name = path.Join(subdir, name)
					}
				}
			}
			if !slices.Contains([]string{"bin", "rom", "img", "bios", "zip", "pce", "dat", "fw", "nds", "sys", "lo", "a500", "a600", "a1200", "a4000"}, ext(name)) {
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
