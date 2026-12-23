// Package netiso defines the local protocol between the unprivileged dashboard
// and the container's Samba supervisor. Only the supervisor ever runs smbd.
package netiso

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const (
	Socket        = "/run/tater-netiso/control.sock"
	Root          = "/xbox"
	MiSTerRoot    = "/mister"
	MiSTerGames   = MiSTerRoot + "/games"
	MiSTerPath    = "/mister" // Local control socket route, never a user-provided path.
	ConnectXPath  = "/xbox360"
	ConnectXGames = "/xbox360/games"
	ROMSharePath  = "/rom-share"
	LibraryMount  = "/run/tatermount/library"
)

type Options struct {
	Enabled  bool   `json:"enabled"`
	Share    string `json:"share"`
	User     string `json:"user"`
	ClientIP string `json:"clientIP,omitempty"`
}
type Update struct {
	Options
	Password string `json:"password,omitempty"`
}
type Status struct {
	Options
	Available     bool   `json:"available"`
	Running       bool   `json:"running"`
	Configured    bool   `json:"configured"`
	Folder        bool   `json:"folder"`
	Uploads       bool   `json:"uploads,omitempty"`
	Library       bool   `json:"library,omitempty"`
	DiscoveryHost string `json:"discoveryHost,omitempty"`
	Problem       string `json:"problem,omitempty"`
}

func Defaults() Options { return Options{Share: "TaterXbox", User: "xbox"} }

func MiSTerDefaults() Options { return Options{Share: "TaterMiSTer", User: "mister"} }

func ConnectXDefaults() Options { return Options{Share: "xbox360", User: "xbox360"} }

func ROMShareDefaults() Options { return Options{Share: "TaterROMs", User: "roms"} }

// Only the named console can negotiate the legacy dialect. Never accept
// hostnames, subnets, wildcards or a client selector on a modern share.
func (o Options) ValidateFor(route string) error {
	if err := o.Validate(); err != nil {
		return err
	}
	if route == ConnectXPath {
		if !o.Enabled && o.ClientIP == "" {
			return nil
		}
		ip, err := netip.ParseAddr(o.ClientIP)
		if err != nil || !ip.Is4() || !ip.IsPrivate() {
			return errors.New("Enter the Xbox 360's private IPv4 address")
		}
	} else if o.ClientIP != "" {
		return errors.New("A console address is only used by Xbox 360 ConnectX")
	}
	return nil
}

// Keep cifs_mount.ini compatible with both shell-based and line-based readers.
// In particular, commas delimit CIFS mount options.
var iniPassword = regexp.MustCompile("^[a-zA-Z0-9_.@%+=!-]{8,128}$")

func ValidMiSTerPassword(password string) bool { return iniPassword.MatchString(password) }

var name = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]{0,30}$")

func (o Options) Validate() error {
	if !name.MatchString(o.User) || !name.MatchString(o.Share) {
		return errors.New("Use 1–31 letters, digits, hyphens or underscores, starting with a letter")
	}
	switch strings.ToLower(o.Share) {
	case "global", "globals", "homes", "printers", "ipc", "admin":
		return errors.New("Choose a different share name")
	}
	return nil
}

type Game struct {
	Title string `json:"title"`
	Path  string `json:"path"`
}
type Library struct {
	Games   []Game `json:"games"`
	Skipped int    `json:"skipped"`
}

func validPath(path string) bool {
	if !fs.ValidPath(path) || len(path) >= 240 || strings.ContainsAny(path, "\\:*?\"<>|;=") ||
		strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return false
	}
	for _, s := range strings.Split(path, "/") {
		if strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
			return false
		}
	}
	return true
}

// List is deliberately independent of the ROM download index. Stellar opens
// these paths over SMB. Never publish a host path or an HTTP download URL.
func List(root string) (Library, error) {
	lib := Library{Games: []Game{}}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return lib, errors.New("Xbox directory unavailable")
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			lib.Skipped++
			return nil
		}
		if p == root {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || strings.EqualFold(d.Name(), "Tater Tube") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(d.Name())
		switch strings.ToLower(ext) {
		case ".iso", ".cso", ".xiso":
		default:
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !validPath(rel) {
			lib.Skipped++
			return nil
		}
		title := strings.TrimSuffix(d.Name(), ext)
		if strings.HasSuffix(strings.ToLower(title), ".xiso") {
			title = title[:len(title)-5]
		}
		if len(lib.Games) >= 24000 {
			return fmt.Errorf("Xbox folder contains more than %d images", len(lib.Games))
		}
		lib.Games = append(lib.Games, Game{title, rel})
		return nil
	})
	sort.SliceStable(lib.Games, func(i, j int) bool { return strings.ToLower(lib.Games[i].Title) < strings.ToLower(lib.Games[j].Title) })
	return lib, err
}

// ShareRoot is shared by the Samba supervisor and the NetISO catalog. A
// requested projection must never fall back to exposing compressed files.
func MountEnabled() bool { return os.Getenv("TATERMOUNT") == "1" }
func ShareRoot(root string) string {
	if MountEnabled() && (root == Root || root == MiSTerRoot) {
		return "/run/tatermount" + root
	}
	return root
}

func LibraryShareRoot(route string) string {
	switch route {
	case ROMSharePath:
		return LibraryMount + "/roms"
	case MiSTerPath:
		return LibraryMount + "/mister"
	case ConnectXPath:
		return LibraryMount + "/xbox360"
	default:
		return LibraryMount + "/xbox"
	}
}
