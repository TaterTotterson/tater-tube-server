// Package taterfoil builds read-only Tinfoil shops from a published Game Library.
package taterfoil

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type Options struct {
	Enabled bool   `json:"enabled"`
	User    string `json:"user"`
	Retro   bool   `json:"retro"`
}

type Update struct {
	Options
	Password       string  `json:"password,omitempty"`
	WelcomeMessage *string `json:"welcomeMessage,omitempty"`
}

// The workspace sees shop settings and whether a password has been set.
type credentials struct {
	Options
	Welcome string `json:"welcomeMessage,omitempty"`
	Hash    []byte
	Secret  []byte
}

type Shop struct{ credentials }

const defaultWelcomeMessage = "Welcome to Tater Foil\nTater Tube Server"
const welcomeMessageLimit = 240

func (s Shop) WelcomeMessage() string {
	if s.Welcome == "" {
		return defaultWelcomeMessage
	}
	return s.Welcome
}

func (s Shop) Configured() bool { return len(s.Hash) > 0 }

func (s Shop) Authenticate(user, password string) bool {
	return s.Enabled && user == s.User && len(password) <= 72 && bcrypt.CompareHashAndPassword(s.Hash, []byte(password)) == nil
}

type Store struct {
	mu     sync.Mutex
	dir    string
	active Shop
}

var userName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,30}$`)
var ErrStorage = errors.New("Could not load or save Tater Foil settings")

// Settings are independent of scheduled scans and survive a catalog rebuild.
// Return immutable snapshots so no download holds a lock over the network.
func (s *Store) Settings(dir string, change *Update) (Shop, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filename := filepath.Join(dir, "tater-foil.json")
	if s.dir != dir || s.active.User == "" {
		saved := credentials{Options: Options{User: "switch", Retro: true}}
		buf, err := os.ReadFile(filename)
		if err == nil {
			if json.Unmarshal(buf, &saved) != nil || !userName.MatchString(saved.User) || (saved.Enabled && (len(saved.Secret) != 32 || len(saved.Hash) == 0)) {
				return Shop{}, ErrStorage
			}
		} else if !os.IsNotExist(err) {
			return Shop{}, ErrStorage
		}
		s.active = Shop{saved}
		s.dir = dir
	}
	if change == nil {
		return s.active, nil
	}
	next := s.active.credentials
	if change.WelcomeMessage != nil {
		message := strings.TrimSpace(strings.ReplaceAll(*change.WelcomeMessage, "\r\n", "\n"))
		if utf8.RuneCountInString(message) > welcomeMessageLimit ||
			strings.ContainsFunc(message, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
			return Shop{}, errors.New("Use up to 240 characters and line breaks in the welcome message")
		}
		next.Welcome = message
	}
	if !change.Enabled {
		next.Enabled = false
		next.Secret = nil
	} else {
		if !userName.MatchString(change.User) {
			return Shop{}, errors.New("Choose a username of 1–31 letters, digits, periods, underscores or hyphens starting with a letter or digit")
		}
		if p := change.Password; p != "" {
			if len(p) < 8 || len(p) > 72 || strings.IndexFunc(p, unicode.IsControl) >= 0 {
				return Shop{}, errors.New("Use a password of 8–72 bytes without control characters")
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
			if err != nil {
				return Shop{}, ErrStorage
			}
			next.Hash = hash
		}
		if len(next.Hash) == 0 {
			return Shop{}, errors.New("Set a dedicated Switch password")
		}
		if next.Options != change.Options || change.Password != "" {
			next.Secret = make([]byte, 32)
			rand.Read(next.Secret)
		}
		next.Options = change.Options
	}
	if os.MkdirAll(dir, 0700) != nil {
		return Shop{}, ErrStorage
	}
	tmp, err := os.CreateTemp(dir, ".foil-*")
	if err != nil {
		return Shop{}, ErrStorage
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(next)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err != nil || closeErr != nil || os.Rename(tmp.Name(), filename) != nil {
		return Shop{}, ErrStorage
	}
	s.active = Shop{next}
	return s.active, nil
}
