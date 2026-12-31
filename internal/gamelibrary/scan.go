// Package gamelibrary indexes ROM trees for paired players.
package gamelibrary

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/taterpak"
	"github.com/TaterTotterson/tater-tube-server/internal/xboxdisc"
)

type Settings struct {
	TaterPak           taterpak.Options  `json:"taterpak"`
	OnlineCovers       bool              `json:"onlineCovers"`
	SaveCovers         bool              `json:"saveCovers"`
	Root               string            `json:"root"`
	BIOS               string            `json:"bios"`
	Mappings           map[string]string `json:"mappings"`
	Automatic          bool              `json:"automatic"`
	FullScanHours      int               `json:"fullScanHours,omitempty"`
	ChangeCheckMinutes int               `json:"changeCheckMinutes,omitempty"`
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
	ID            string        `json:"id"`
	ContentID     string        `json:"contentID,omitempty"`
	NativeIDType  string        `json:"nativeIdType,omitempty"`
	NativeID      string        `json:"nativeId,omitempty"`
	XboxTitleID   uint32        `json:"xboxTitleId,omitempty"`
	Region        string        `json:"region,omitempty"`
	Developer     string        `json:"developer,omitempty"`
	Publisher     string        `json:"publisher,omitempty"`
	System        string        `json:"system"`
	Folder        string        `json:"folder,omitempty"`
	Title         string        `json:"title"`
	Genre         string        `json:"genre,omitempty"`
	Year          string        `json:"year,omitempty"`
	Description   string        `json:"description,omitempty"`
	Art           string        `json:"art,omitempty"`
	Files         []File        `json:"files"`
	SwitchInstall *SwitchBundle `json:"switchInstall,omitempty"`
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
	dirs         inventory
	recheck      map[string]bool
	descriptors  map[string][]string
	managed      *management
	packed       map[string]*taterpak.Archive
	sourcePaks   map[string]*taterpak.Archive
	cachedPaks   map[string]cachedPak
	Archives     int
	covers       map[string]coverSource
	artwork      coverTracker
	Revision     string
	Settings     Settings
	Folders      []Folder
	Catalog      Catalog
	Scanned      time.Time
	Skipped      int
	files        map[string]entry
	games        map[string]*Game
	libraryFiles int
	libraryBytes int64
}

// GameInfo returns metadata for a known game without exposing the file list.
func (idx *Index) GameInfo(id string) (Game, bool) {
	if game := idx.games[id]; game != nil {
		info := *game
		info.Files = nil
		return info, true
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
	if a := idx.packed[rel]; a != nil && root == idx.Settings.Root {
		if m, ok := a.Member(path.Base(rel)); ok {
			f.Size = m.Size
			f.Version = m.SHA256
		}
	}
	idx.files[f.ID] = entry{root, rel, f}
	return f
}

// Only opaque IDs in the last successful scan may be opened. Re-check the
// root boundary at open time even if the library has changed since scanning.
func (idx *Index) Open(id string) (*os.File, File, error) {
	e, ok := idx.files[id]
	if !ok || idx.IsPacked(id) {
		return nil, File{}, fs.ErrNotExist
	}
	return openEntry(e)
}

func openEntry(e entry) (*os.File, File, error) {
	f, err := os.OpenInRoot(e.root, e.rel)
	if err != nil {
		return nil, File{}, err
	}
	if !MatchesRawFileVersion(f, e.file.Version) {
		f.Close()
		return nil, File{}, fs.ErrNotExist
	}
	return f, e.file, nil
}

// MatchesRawFileVersion also lets a long transfer detect in-place edits to its
// open source. Packed downloads check the archive identity and its member hash.
func MatchesRawFileVersion(f *os.File, expected string) bool {
	info, err := f.Stat()
	return err == nil && info.Mode().IsRegular() && version(info) == expected
}

type metadata struct {
	Region      string `xml:"region"`
	Developer   string `xml:"developer"`
	Publisher   string `xml:"publisher"`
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
	if game.System == "xbox" && ext(rel) == "cci" {
		stem, _ := xboxdisc.CCIName(rel)
		base = path.Base(stem)
	}
	a := idx.packed[rel]
	if a != nil {
		p := a.Metadata
		game.ContentID = p.ContentID
		game.NativeIDType, game.NativeID = p.NativeIDType, p.NativeID
		if (game.System == "xbox" || game.System == "xbox360") && p.NativeIDType == "title_id" && len(p.NativeID) == 8 {
			if value, err := strconv.ParseUint(p.NativeID, 16, 32); err == nil {
				game.XboxTitleID = uint32(value)
			}
		}
		if strings.TrimSpace(m.Name) == "" {
			m.Name = p.Title
		}
		if !yearPattern.MatchString(short(m.Date, 4)) {
			m.Date = p.Year
		}
		if m.Genre == "" {
			m.Genre = p.Genre
		}
		if m.Description == "" {
			m.Description = p.Description
		}
		if m.Region == "" {
			m.Region = p.Region
		}
		if m.Developer == "" {
			m.Developer = p.Developer
		}
		if m.Publisher == "" {
			m.Publisher = p.Publisher
		}
	}
	game.Region = short(m.Region, 80)
	game.Developer = short(m.Developer, 160)
	game.Publisher = short(m.Publisher, 160)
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
			return
		}
	}
}

var cueTrack = regexp.MustCompile(`(?i)^\s*FILE\s+(?:"([^"]+)"|(\S+))`)

// A GDI track lists number, LBA, type, sector size, filename, byte offset.
var gdiTrack = regexp.MustCompile(`^\d+\s+\d+\s+\d+\s+\d+\s+(?:"([^"]+)"|(\S+))\s+\d+$`)

// Keep the relative layout of playlists and CUE/GDI tracks. Never follow a
// reference outside the game's own directory or into an ignored folder.
func (idx *Index) bundle(root *os.Root, rel string, available map[string]fs.FileInfo, previous *Index, reuse inventory) ([]string, error) {
	dir := path.Dir(rel)
	result := []string{rel}
	seen := map[string]bool{rel: true}
	for i := 0; i < len(result); i++ {
		file := result[i]
		kind := ext(file)
		if kind != "m3u" && kind != "cue" && kind != "gdi" {
			continue
		}
		if a := idx.packed[file]; a != nil {
			// TPKX describes an exact two-member BIN/CUE pair. Never parse
			// an archived descriptor as a reference to other host files.
			if kind != "cue" || len(a.Members) != 2 {
				return nil, fs.ErrInvalid
			}
			for _, m := range a.Members {
				ref := path.Join(path.Dir(file), m.Name)
				if !seen[ref] {
					result = append(result, ref)
					seen[ref] = true
				}
			}
			continue
		}
		if available[file].Size() > 1<<20 {
			return nil, errors.New("descriptor too large")
		}
		var refs []string
		var cached bool
		if reuse[path.Dir(file)] != nil {
			refs, cached = previous.descriptors[file]
		}
		if !cached {
			var err error
			refs, err = descriptorRefs(root, file, kind)
			if err != nil {
				return nil, err
			}
		}
		idx.descriptors[file] = refs
		// A playlist in an unchanged directory can refer to a changed child.
		for _, ref := range refs {
			if available[ref] == nil || !slices.Contains([]string{"cue", "chd", "gdi", "cdi", "bin", "wav", "ogg", "flac", "mp3", "iso", "pbp", "img", "raw", "ape"}, ext(ref)) || len(result) > 256 || (dir != "." && !strings.HasPrefix(ref, dir+"/")) {
				return nil, errors.New("missing or invalid track")
			}
			if !seen[ref] {
				seen[ref] = true
				result = append(result, ref)
			}
		}
	}
	return result, nil
}

func descriptorRefs(root *os.Root, file, kind string) ([]string, error) {
	f, err := root.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var refs []string
	seen := map[string]bool{}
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
					return nil, errors.New("invalid GDI track count")
				}
				remaining = count
				continue
			}
			m := gdiTrack.FindStringSubmatch(line)
			if remaining == 0 || m == nil || !slices.Contains([]string{"bin", "raw"}, ext(m[1]+m[2])) {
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
		if !safe(name) {
			return nil, errors.New("invalid track")
		}
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
			if len(refs) > 256 {
				return nil, errors.New("too many tracks")
			}
		}
	}

	if kind == "gdi" && remaining != 0 {
		return nil, errors.New("incomplete GDI")
	}
	if scanner.Err() != nil {
		return nil, scanner.Err()
	}
	return refs, nil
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
			if format == xboxContentFormat && system.ID == "xbox360" {
				continue
			}
			if !slices.Contains(system.extensions, format) {
				continue systems
			}
		}
		ids = append(ids, system.ID)
	}
	return ids
}

func Scan(cfg Settings) (*Index, error) {
	return scan(context.Background(), cfg, func() error { return nil }, nil)
}

func inBackup(dir string) bool {
	if dir == "" {
		return false
	}
	real, _ := filepath.EvalSymlinks(dir)
	for _, name := range []string{filepath.Clean(dir), real} {
		for _, part := range strings.Split(filepath.ToSlash(name), "/") {
			if strings.EqualFold(part, backupDir) {
				return true
			}
		}
	}
	return false
}

// Some network mounts briefly return ENOTDIR when opening a directory
// they just listed. Retry just that directory, never publish a partial tree
// if the share remains unavailable.
type scanFS struct {
	fs.FS
	ctx context.Context
}

func (s scanFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(s.FS, name)
	if name != "." && errors.Is(err, syscall.ENOTDIR) {
		select {
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		case <-time.After(200 * time.Millisecond):
			return fs.ReadDir(s.FS, name)
		}
	}
	return entries, err
}

func scan(ctx context.Context, cfg Settings, checkpoint func() error, previous *Index) (*Index, error) {
	return scanTree(ctx, cfg, checkpoint, previous, nil)
}

func scanTree(ctx context.Context, cfg Settings, checkpoint func() error, previous *Index, reuse inventory) (*Index, error) {
	if cfg.FullScanHours < 0 || cfg.FullScanHours > 168 || cfg.ChangeCheckMinutes < 0 || cfg.ChangeCheckMinutes > 1440 {
		return nil, errors.New("choose a full scan interval of 1–168 hours and a folder check interval of 1–1440 minutes")
	}
	if inBackup(cfg.Root) || inBackup(cfg.BIOS) {
		return nil, errors.New("choose a folder outside TaterPak backups")
	}
	if err := cfg.TaterPak.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.checkCache(); err != nil {
		return nil, err
	}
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
	var candidates, numberedCCI []string
	var archives []string
	var packages []string
	packageFiles := map[string][]string{}
	packageTitleIDs := map[string]uint32{}
	extracted := map[string]bool{}
	extractedDirs := map[string]string{}
	occupied := map[string]bool{}
	parents := map[string]string{}
	systemGroups := map[string]bool{}
	known := map[string]bool{}
	recent := time.Now().Add(-time.Minute)
	for _, s := range Systems {
		for _, x := range s.extensions {
			known[x] = true
		}
	}
	idx.dirs = inventory{}
	idx.recheck = map[string]bool{}
	idx.descriptors = map[string][]string{}
	tree := libraryFS{scanFS{root.FS(), ctx}, root, reuse, idx.dirs}
	err = fs.WalkDir(tree, ".", func(rel string, d fs.DirEntry, err error) error {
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
		occupied[strings.ToLower(rel)] = true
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
			if rel != "." && !inherited && (system != nil || (manual && cfg.Mappings[rel] != "ignore")) {
				systemGroups[path.Dir(rel)] = true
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
		x := ext(rel)
		if x == "tpak" {
			if !cfg.TaterPak.Disabled {
				archives = append(archives, rel)
			}
			return nil
		}
		dir := path.Dir(rel)
		key := parents[dir]
		systemID := cfg.Mappings[key]
		if systemID == "" {
			systemID = folders[key].Match
		}
		// Switch trees often also contain ZIPs of themes, saves and metadata.
		if (systemID == "switch" || systemID == "switch2") && known[x] &&
			!slices.Contains(lookup(systemID).extensions, x) {
			return nil
		}
		packageHeader, packagePart := false, false
		if systemID == "xbox360" || systemID == "" {
			packageHeader = x == "" && xboxPackagePath(rel)
			packagePart = xboxPackagePart(rel)
		}
		if systemID == "xbox360" && known[x] && x != "iso" {
			return nil
		}
		// Avoid a round trip per irrelevant file on network shares.
		if !known[x] && !packageHeader && !packagePart && d.Name() != "gamelist.xml" && !slices.Contains([]string{"msu", "pcm", "png", "jpg", "jpeg", "webp", "wav", "ogg", "flac", "mp3", "img", "raw", "ape"}, x) {
			return nil
		}
		listing := idx.dirs[dir]
		fi := listing.info[rel]
		if fi == nil {
			fi, err = d.Info()
			if err != nil {
				return err
			}
			// A freshly closed SMB file can retain its creation timestamp in
			// directory listings until first opened. Capture the actual version
			// now, keeping the inexpensive directory lookup for older games.
			if (known[x] || packageHeader || packagePart) && fi.ModTime().After(recent) {
				if f, openErr := root.Open(rel); openErr == nil {
					fresh, statErr := f.Stat()
					f.Close()
					if statErr == nil && os.SameFile(fi, fresh) && fresh.Mode().IsRegular() {
						fi = fresh
					}
				}
			}
			listing.info[rel] = fi
		}
		if x == "cci" {
			_, part := xboxdisc.CCIName(rel)
			if part != 0 {
				numberedCCI = append(numberedCCI, rel)
			}
			// Nintendo 3DS cartridge images can also use the .cci suffix.
			if !isXboxCCI(root, rel) {
				return nil
			}
		}
		// An empty .msu is a valid marker for music-only games.
		if fi.Size() == 0 && x != "msu" {
			if (known[x] || packageHeader || packagePart) && fi.ModTime().After(recent) {
				idx.recheck[dir] = true
			}
			return nil
		}
		if packageHeader || packagePart {
			if packageHeader {
				if reuse[dir] == nil {
					listing.indexXboxPackage(root, rel, fi)
				}
				packages = append(packages, rel)
			}
			info[rel] = fi
			return nil
		}
		if systemID == "" && strings.EqualFold(d.Name(), "default.xex") {
			if reuse[dir] == nil {
				listing.xboxExecutable = xboxExecutable(root, rel)
			}
			if listing.xboxExecutable {
				extracted[rel] = true
				extractedDirs[dir] = key
				candidates = append(candidates, rel)
				return nil
			}
		}
		if x == "msu" || x == "pcm" {
			info[rel] = fi
			msu.add(rel)
			return nil
		}
		if d.Name() == "gamelist.xml" {
			if reuse[dir] == nil {
				listing.metadata = map[string]metadata{}
				readMetadata(root, rel, listing.metadata)
			}
			maps.Copy(meta, listing.metadata)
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
	idx.packed = map[string]*taterpak.Archive{}
	idx.sourcePaks = make(map[string]*taterpak.Archive, len(archives))
	var prior map[string]*taterpak.Archive
	if previous != nil && previous.Settings.Root == cfg.Root {
		prior = previous.sourcePaks
	}
	for _, source := range archives {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		dir := path.Dir(source)
		a := prior[source]
		if reuse[dir] == nil || a == nil {
			a, err = taterpak.RefreshInRoot(ctx, root, source, a)
			if err != nil {
				idx.Skipped++
				continue
			}
		}
		conflict := false
		for _, m := range a.Members {
			rel := path.Join(dir, m.Name)
			if occupied[strings.ToLower(rel)] || !safe(rel) || m.Size == 0 {
				conflict = true
			}
		}
		if conflict {
			idx.Skipped++
			continue
		}
		idx.sourcePaks[source] = a
		idx.Archives++
		for _, m := range a.Members {
			rel := path.Join(dir, m.Name)
			occupied[strings.ToLower(rel)] = true
			idx.packed[rel] = a
			info[rel] = a.Source
			if xboxPackagePath(rel) {
				packages = append(packages, rel)
			}
			// The CUE is the sole launch entry for a paired archive. A
			// .bin track on its own would introduce unrelated system guesses.
			if len(a.Members) == 2 && ext(rel) == "bin" {
				continue
			}
			if ext(rel) == "cci" {
				if _, part := xboxdisc.CCIName(rel); part != 0 {
					numberedCCI = append(numberedCCI, rel)
				}
			}
			if known[ext(rel)] {
				candidates = append(candidates, rel)
			}
		}
	}
	var packageCache taterpak.Store
	defer packageCache.Close()
	for _, rel := range packages {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		pkg, ok := idx.dirs[path.Dir(rel)].packages[rel]
		if a := idx.packed[rel]; a != nil {
			name := path.Base(rel)
			if m, exists := a.Member(name); exists && len(a.Members) == 1 &&
				(strings.EqualFold(path.Base(path.Dir(rel)), "000D0000") || m.Size <= 1<<20) {
				if f, openErr := packageCache.Open(ctx, a, name, false); openErr == nil {
					pkg, ok = parseXboxPackage(f, rel, m.Size)
					f.Close()
				}
			}
		}
		if !ok {
			idx.Skipped++
			continue
		}
		files := pkg.files(rel, func(part string) int64 {
			if a := idx.packed[part]; a != nil {
				if member, exists := a.Member(path.Base(part)); exists && len(a.Members) == 1 {
					return member.Size
				}
				return 0
			}
			if fi := info[part]; fi != nil {
				return fi.Size()
			}
			return 0
		})
		if len(files) == 0 {
			idx.Skipped++
			continue
		}
		packageFiles[rel] = files
		packageTitleIDs[rel] = pkg.titleID
		candidates = append(candidates, rel)
	}
	if len(archives) > 0 || len(packages) > 0 {
		slices.Sort(candidates)
	}
	if len(extractedDirs) > 0 {
		// An extracted title can contain .bin and other game-like files.
		// Its launcher identifies the entire tree for system matching.
		candidates = slices.DeleteFunc(candidates, func(rel string) bool {
			if extracted[rel] {
				return false
			}
			key := parents[path.Dir(rel)]
			for dir := path.Dir(rel); ; dir = path.Dir(dir) {
				if extractedDirs[dir] == key {
					return true
				}
				if dir == "." {
					return false
				}
			}
		})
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
		if packageFiles[rel] != nil || extracted[rel] {
			format = xboxContentFormat
		}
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
		// Once a parent contains a named system, keep its other children
		// separate. An ambiguous ZIP under microsoft/xbox360 should prompt
		// for that folder, never for all of microsoft (including xbox).
		if systemGroups[key] && dir != key {
			child, _, _ := strings.Cut(strings.TrimPrefix(dir, key+"/"), "/")
			group = path.Join(key, child)
		}
		if len(possible[group]) == 0 && len(possible[dir]) != 0 {
			top := group
			group = dir
			for group != top && len(possible[path.Dir(group)]) > 0 {
				group = path.Dir(group)
			}
		}
		parents[dir] = group
		if folders[group] == nil {
			folders[group] = &Folder{Path: group}
		}
	}
	embedded := map[string]string{}
	consensus := map[string]string{}
	for _, rel := range candidates {
		row := folders[parents[path.Dir(rel)]]
		if a := idx.packed[rel]; a != nil && a.Metadata.System != "" {
			if s := lookup(a.Metadata.System); s != nil && slices.Contains(s.extensions, ext(rel)) {
				embedded[rel] = s.ID
			}
		}
		if row.Count == 0 {
			consensus[row.Path] = embedded[rel]
		} else if consensus[row.Path] != embedded[rel] {
			consensus[row.Path] = ""
		}
		row.Count++
		if ids := possible[row.Path]; len(ids) == 1 {
			row.Match = ids[0]
		}
	}
	for _, row := range folders {
		if id := consensus[row.Path]; id != "" {
			row.Match = id
		}
		if row.Count > 0 || row.Match != "" || cfg.Mappings[row.Path] != "" {
			idx.Folders = append(idx.Folders, *row)
		}
	}
	sort.Slice(idx.Folders, func(i, j int) bool { return idx.Folders[i].Path < idx.Folders[j].Path })
	tracks := map[string]bool{}
	cciSets := xboxCCISets(numberedCCI, info)
	for _, rel := range candidates {
		if err := checkpoint(); err != nil {
			return nil, err
		}
		if extracted[rel] {
			continue // An extracted Xbox 360 game is not a package.
		}
		key := parents[path.Dir(rel)]
		id := cfg.Mappings[key]
		if id == "" {
			id = embedded[rel]
		}
		if id == "" {
			id = folders[key].Match
		}
		system := lookup(id)
		group, packaged := packageFiles[rel]
		if system == nil || (!slices.Contains(system.extensions, ext(rel)) && !packaged) {
			idx.Skipped++
			continue
		}
		if parts, numbered := cciSets[rel]; !packaged && id == "xbox" && numbered {
			if len(parts) == 0 {
				continue
			}
			group = parts
		} else if !packaged {
			group, err = idx.bundle(root, rel, info, previous, reuse)
			if err != nil {
				idx.Skipped++
				continue
			}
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
		if id == "xbox360" {
			game.XboxTitleID = packageTitleIDs[rel]
		}
		details := meta[rel]
		if packaged && details.Name == "" {
			details.Name = xboxPackageTitle(rel)
		}
		idx.describe(&game, key, rel, details, images)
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
		if g.System == "xbox" && previous != nil {
			if old := previous.games[g.ID]; old != nil && old.XboxTitleID != 0 && len(old.Files) == len(g.Files) {
				sameFiles := true
				for j, file := range g.Files {
					if file.ID != old.Files[j].ID || file.Version != old.Files[j].Version {
						sameFiles = false
						break
					}
				}
				if sameFiles {
					g.XboxTitleID = old.XboxTitleID
				}
			}
		}
		if g.System == "xbox" && g.XboxTitleID == 0 {
			if err := checkpoint(); err != nil {
				return nil, err
			}
			g.XboxTitleID = idx.xboxDiscTitleID(*g)
		}
		if g.NativeID == "" && (g.System == "xbox" || g.System == "xbox360") && g.XboxTitleID != 0 {
			g.NativeIDType, g.NativeID = "title_id", fmt.Sprintf("%08X", g.XboxTitleID)
		}
		if g.NativeID == "" && g.System == "switch" {
			if id, ok := SwitchBaseApplicationID(*g); ok {
				g.NativeIDType, g.NativeID = "title_id", fmt.Sprintf("%016X", id)
			}
		}
		if g.NativeID == "" {
			if previous != nil {
				g.NativeIDType, g.NativeID = matchingNativeID(previous.games[g.ID], g)
			}
			if g.NativeID == "" {
				g.NativeIDType, g.NativeID = idx.looseNativeID(root, *g)
			}
		}
		idx.games[g.ID] = g
		if g.Art != "" {
			idx.artwork.stats.Local++
		} else if cfg.OnlineCovers {
			rel := idx.files[g.Files[0].ID].rel
			idx.onlineCover(g, parents[path.Dir(rel)], rel)
		}
	}
	if reuse != nil {
		idx.Catalog.BIOS = previous.Catalog.BIOS
		for _, files := range idx.Catalog.BIOS {
			for _, file := range files {
				idx.files[file.ID] = previous.files[file.ID]
			}
		}
	} else if cfg.BIOS != "" {
		if !filepath.IsAbs(cfg.BIOS) || filepath.Clean(cfg.BIOS) == "/" || filepath.Clean(cfg.BIOS) == filepath.Clean(cfg.Root) {
			return nil, errors.New("choose a separate BIOS folder")
		}
		b, err := os.OpenRoot(cfg.BIOS)
		if err != nil {
			return nil, err
		}
		defer b.Close()
		err = fs.WalkDir(scanFS{b.FS(), ctx}, ".", func(rel string, d fs.DirEntry, err error) error {
			if err := checkpoint(); err != nil {
				return err
			}
			if err != nil {
				return err
			}
			if d.IsDir() && strings.EqualFold(d.Name(), backupDir) {
				return fs.SkipDir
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
	idx.libraryFiles, idx.libraryBytes = idx.libraryStorageTotals()
	return idx, nil
}
