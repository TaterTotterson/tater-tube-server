package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

const (
	autoArtworkRetryInterval = 24 * time.Hour
	autoArtworkBatchSize     = 25
)

// Misses are retried daily, while new or changed media is checked on its next
// automatic scan. Keeping this apart from the player index avoids sending the
// lookup state to every client.
type autoArtworkState struct {
	Config   string           `json:"config"`
	Attempts map[string]int64 `json:"attempts"`
}

func autoArtworkStatePath(cfg *config.Config) string {
	return filepath.Join(taterLocalLibraryDataDir(cfg), "auto-artwork.json")
}

func autoArtworkConfigFingerprint(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	settings := struct {
		TMDBEnabled    bool   `json:"tmdb_enabled"`
		TMDBKey        string `json:"tmdb_key"`
		AudioDBEnabled bool   `json:"audiodb_enabled"`
		AudioDBKey     string `json:"audiodb_key"`
	}{
		TMDBEnabled:    cfg.LocalMedia.TMDBEnabled == nil || *cfg.LocalMedia.TMDBEnabled,
		TMDBKey:        strings.TrimSpace(cfg.LocalMedia.TMDBAPIKey),
		AudioDBEnabled: cfg.LocalMedia.AudioDBEnabled == nil || *cfg.LocalMedia.AudioDBEnabled,
		AudioDBKey:     strings.TrimSpace(cfg.LocalMedia.AudioDBAPIKey),
	}
	raw, _ := json.Marshal(settings)
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func readAutoArtworkState(cfg *config.Config) autoArtworkState {
	state := autoArtworkState{Attempts: map[string]int64{}}
	raw, err := os.ReadFile(autoArtworkStatePath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return state
	}
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	if err != nil {
		slog.Warn("Could not read automatic artwork state; retrying missing art", "error", err)
		return autoArtworkState{Attempts: map[string]int64{}}
	}
	if state.Attempts == nil {
		state.Attempts = map[string]int64{}
	}
	return state
}

func autoArtworkStateCurrent(cfg *config.Config) bool {
	state := readAutoArtworkState(cfg)
	return state.Config == autoArtworkConfigFingerprint(cfg)
}

func autoArtworkChangedFiles(previous, current taterLocalLibraryIndex) (map[string]bool, map[string]bool) {
	old := make(map[string]taterLocalLibraryFileIndex, len(previous.Files))
	for _, file := range previous.Files {
		old[file.Key] = file
	}
	videos, albums := map[string]bool{}, map[string]bool{}
	for _, file := range current.Files {
		before, exists := old[file.Key]
		if exists && before.SizeBytes == file.SizeBytes && before.ModifiedUnixNano == file.ModifiedUnixNano {
			continue
		}
		switch file.LibraryType {
		case "movies":
			videos[taterVideoMediaID(file.CategoryID, file.SourceIndex, "movie", file.Path)] = true
		case "tv":
			show := strings.SplitN(cleanLocalRelativePath(file.Path), "/", 2)
			if len(show) == 2 {
				videos[taterVideoMediaID(file.CategoryID, file.SourceIndex, "show", show[0])] = true
			}
		case "music":
			album := cleanLocalRelativePath(filepath.ToSlash(filepath.Dir(file.Path)))
			albums[taterMusicAlbumID(file.CategoryID, file.SourceIndex, album)] = true
		}
	}
	return videos, albums
}

func autoArtworkSelections(cfg *config.Config, previous, current taterLocalLibraryIndex, now time.Time) (autoArtworkState, map[string]bool, map[string]bool) {
	state := readAutoArtworkState(cfg)
	fingerprint := autoArtworkConfigFingerprint(cfg)
	if state.Config != fingerprint {
		state.Attempts = map[string]int64{}
	}
	state.Config = fingerprint
	changedVideos, changedAlbums := autoArtworkChangedFiles(previous, current)
	previousVideos := make(map[string]taterLocalVideoIndex, len(previous.Videos))
	for _, video := range previous.Videos {
		previousVideos[video.ID] = video
	}
	previousAlbums := make(map[string]taterLocalMusicAlbumIndex, len(previous.Albums))
	for _, album := range previous.Albums {
		previousAlbums[album.ID] = album
	}
	selectedVideos, selectedAlbums := map[string]bool{}, map[string]bool{}
	remaining := map[string]int64{}
	choose := func(key, id string, needs, changed bool, selected map[string]bool, limit int) {
		if !needs {
			return
		}
		last := state.Attempts[key]
		if last > 0 {
			remaining[key] = last
		}
		if len(selected) >= limit || (!changed && last > 0 && now.Sub(time.Unix(last, 0)) < autoArtworkRetryInterval) {
			return
		}
		selected[id] = true
		remaining[key] = now.Unix()
	}
	// New media goes first so an old unmatched title cannot delay its artwork.
	for pass := 0; pass < 2; pass++ {
		for _, video := range current.Videos {
			if !taterTMDBConfigured(cfg) {
				break
			}
			before, existed := previousVideos[video.ID]
			changed := changedVideos[video.ID] || !existed || (before.HasArtwork && !video.HasArtwork)
			if changed != (pass == 0) || selectedVideos[video.ID] {
				continue
			}
			key := "video:" + video.ID
			if len(selectedVideos) >= autoArtworkBatchSize {
				if last := state.Attempts[key]; last > 0 {
					remaining[key] = last
				}
				continue
			}
			if last := state.Attempts[key]; !changed && last > 0 && now.Sub(time.Unix(last, 0)) < autoArtworkRetryInterval {
				remaining[key] = last
				continue
			}
			choose(key, video.ID, taterVideoArtworkNeedsRefresh(cfg, &current, video), changed, selectedVideos, autoArtworkBatchSize)
		}
		for _, album := range current.Albums {
			before, existed := previousAlbums[album.ID]
			changed := changedAlbums[album.ID] || !existed || (before.HasArtwork && !album.HasArtwork)
			if changed != (pass == 0) || selectedAlbums[album.ID] {
				continue
			}
			needs := (!album.HasArtwork && !album.ArtworkLocked) || len(album.Genres) == 0 ||
				(album.MetadataAvailable && (!album.HasMetadata || (album.ArtistMetadataAvailable && !album.HasArtistMetadata)))
			choose("album:"+album.ID, album.ID, needs, changed, selectedAlbums, autoArtworkBatchSize)
		}
	}
	state.Attempts = remaining
	return state, selectedVideos, selectedAlbums
}
