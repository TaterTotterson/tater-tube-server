// Package gameshare defines the local protocol between the unprivileged dashboard
// and the container's Samba supervisor. Only the supervisor ever runs smbd.
package gameshare

import (
	"errors"
	"os"
	"regexp"
	"strings"
)

const (
	Socket       = "/run/tater-gameshare/control.sock"
	MiSTerRoot   = "/mister"
	MiSTerGames  = MiSTerRoot + "/games"
	MiSTerPath   = "/mister" // Local control socket route, never a user-provided path.
	ROMSharePath = "/rom-share"
	LibraryMount = "/run/tatermount/library"
)

type Options struct {
	Enabled bool   `json:"enabled"`
	Share   string `json:"share"`
	User    string `json:"user"`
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

func MiSTerDefaults() Options { return Options{Share: "TaterMiSTer", User: "mister"} }

func ROMShareDefaults() Options { return Options{Share: "TaterROMs", User: "roms"} }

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

func MountEnabled() bool { return os.Getenv("TATERMOUNT") == "1" }

// ShareRoot is the mounted MiSTer projection when TaterMount is enabled.
func ShareRoot(root string) string {
	if MountEnabled() && root == MiSTerRoot {
		return "/run/tatermount" + root
	}
	return root
}

func LibraryShareRoot(route string) string {
	if route == ROMSharePath {
		return LibraryMount + "/roms"
	}
	return LibraryMount + "/mister"
}
