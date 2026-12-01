package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"golift.io/starr"
	"golift.io/starr/radarr"
	"golift.io/starr/sonarr"
)

type libraryCleanupManager struct {
	name   string
	title  string
	key    string
	search func(context.Context) error
}

func matchLibraryCleanupManager(ctx context.Context, cfg *config.Config, finding libraryCleanupFinding) (libraryCleanupManager, error) {
	var match libraryCleanupManager
	instances := cfg.Arrs.RadarrInstances
	switch finding.LibraryType {
	case "movies", "movie":
	case "series", "tv":
		instances = cfg.Arrs.SonarrInstances
	default:
		return match, errors.New("this library type has no replacement manager")
	}

	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	var lookupFailed bool
	for _, instance := range instances {
		if !boolValue(instance.Enabled, true) || instance.URL == "" || instance.APIKey == "" {
			continue
		}
		remote := &starr.Config{URL: instance.URL, APIKey: instance.APIKey, Client: client}
		var candidate libraryCleanupManager
		var err error
		if finding.LibraryType == "movies" || finding.LibraryType == "movie" {
			candidate, err = matchCleanupRadarr(ctx, remote, instance.Name, finding)
		} else {
			candidate, err = matchCleanupSonarr(ctx, remote, instance.Name, finding)
		}
		if err != nil {
			lookupFailed = true
			continue
		}
		if candidate.search != nil {
			if match.search != nil {
				return libraryCleanupManager{}, errors.New("more than one manager matched this path")
			}
			match = candidate
		}
	}
	if lookupFailed {
		return libraryCleanupManager{}, errors.New("a configured manager could not be checked or returned an ambiguous match")
	}
	if match.search == nil {
		return match, errors.New("no enabled Radarr or Sonarr instance reported this exact file path and size; use the same library paths on both services")
	}
	return match, nil
}

func matchCleanupRadarr(ctx context.Context, remote *starr.Config, name string, finding libraryCleanupFinding) (libraryCleanupManager, error) {
	var match libraryCleanupManager
	client := radarr.New(remote)
	movies, err := client.GetMovieContext(ctx, &radarr.GetMovie{})
	if err != nil {
		return match, err
	}
	for _, movie := range movies {
		if movie == nil || !cleanupPathUnder(movie.Path, finding.Path) {
			continue
		}
		files, err := client.GetMovieFileContext(ctx, movie.ID)
		if err != nil {
			return match, err
		}
		for _, file := range files {
			if file == nil || !cleanupExactFile(movie.Path, file.Path, file.RelativePath, file.Size, finding) {
				continue
			}
			if match.search != nil {
				return libraryCleanupManager{}, errors.New("multiple Radarr files matched")
			}
			match = libraryCleanupManager{name: "Radarr · " + name, title: movie.Title,
				key: cleanupManagerMatchKey("radarr", remote.URL, name, movie.ID, file.ID), search: func(ctx context.Context) error {
					if err := rescanCleanupManager(ctx, remote, "RescanMovie", "movieId", movie.ID); err != nil {
						return err
					}
					_, err := client.SendCommandContext(ctx, &radarr.CommandRequest{Name: "MoviesSearch", MovieIDs: []int64{movie.ID}})
					return err
				}}
		}
	}
	return match, nil
}

func matchCleanupSonarr(ctx context.Context, remote *starr.Config, name string, finding libraryCleanupFinding) (libraryCleanupManager, error) {
	var match libraryCleanupManager
	client := sonarr.New(remote)
	shows, err := client.GetAllSeriesContext(ctx)
	if err != nil {
		return match, err
	}
	for _, show := range shows {
		if show == nil || !cleanupPathUnder(show.Path, finding.Path) {
			continue
		}
		files, err := client.GetSeriesEpisodeFilesContext(ctx, show.ID)
		if err != nil {
			return match, err
		}
		for _, file := range files {
			if file == nil || !cleanupExactFile(show.Path, file.Path, file.RelativePath, file.Size, finding) {
				continue
			}
			if match.search != nil {
				return libraryCleanupManager{}, errors.New("multiple Sonarr files matched")
			}
			episodes, err := client.GetSeriesEpisodesContext(ctx, &sonarr.GetEpisode{SeriesID: show.ID})
			if err != nil {
				return match, err
			}
			var ids []int64
			for _, episode := range episodes {
				if episode != nil && episode.EpisodeFileID == file.ID {
					ids = append(ids, episode.ID)
				}
			}
			if len(ids) == 0 {
				continue
			}
			match = libraryCleanupManager{name: "Sonarr · " + name, title: show.Title,
				key: cleanupManagerMatchKey("sonarr", remote.URL, name, show.ID, file.ID), search: func(ctx context.Context) error {
					if err := rescanCleanupManager(ctx, remote, "RescanSeries", "seriesId", show.ID); err != nil {
						return err
					}
					_, err := client.SendCommandContext(ctx, &sonarr.CommandRequest{Name: "EpisodeSearch", EpisodeIDs: ids})
					return err
				}}
		}
	}
	return match, nil
}

func cleanupManagerMatchKey(kind, address, name string, item, file int64) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d\x00%d", kind, address, name, item, file))
	return hex.EncodeToString(digest[:])
}

func cleanupPathUnder(directory, path string) bool {
	if !filepath.IsAbs(directory) {
		return false
	}
	relative, err := filepath.Rel(directory, path)
	return err == nil && filepath.IsLocal(relative) && relative != "."
}

func cleanupExactFile(directory, absolute, relative string, size int64, finding libraryCleanupFinding) bool {
	if absolute == "" && filepath.IsLocal(relative) {
		absolute = filepath.Join(directory, relative)
	}
	return filepath.IsAbs(absolute) && filepath.Clean(absolute) == finding.Path && size == finding.Size
}

func rescanCleanupManager(ctx context.Context, remote *starr.Config, command, idField string, id int64) error {
	const endpoint = "/api/v3/command"
	body, err := json.Marshal(map[string]any{"name": command, idField: id})
	if err != nil {
		return err
	}
	var result struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	if err := remote.PostInto(ctx, starr.Request{URI: endpoint, Body: bytes.NewReader(body)}, &result); err != nil {
		return err
	}
	if result.ID <= 0 {
		return errors.New("the manager did not return a rescan command ID")
	}
	uri := endpoint + "/" + strconv.FormatInt(result.ID, 10)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		switch strings.ToLower(result.Status) {
		case "completed":
			return nil
		case "failed", "aborted", "cancelled", "orphaned":
			return fmt.Errorf("the manager's rescan %s", result.Status)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := remote.GetInto(ctx, starr.Request{URI: uri}, &result); err != nil {
				return err
			}
		}
	}
}
