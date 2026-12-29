package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/background"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAutomaticArtworkSelectsNewMediaAndThrottlesMisses(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Metadata.RootPath = t.TempDir()
	cfg.LocalMedia.TMDBAPIKey = "test-key"
	now := time.Now().Truncate(time.Second)
	oldID := taterVideoMediaID("movies", 0, "movie", "Old.mkv")
	newID := taterVideoMediaID("movies", 0, "movie", "New.mkv")
	oldAlbumID := taterMusicAlbumID("music", 0, "Old Album")
	newAlbumID := taterMusicAlbumID("music", 0, "New Album")
	old := taterLocalVideoIndex{ID: oldID, LibraryType: "movies", MediaType: "movie"}
	fresh := taterLocalVideoIndex{ID: newID, LibraryType: "movies", MediaType: "movie"}
	previous := taterLocalLibraryIndex{
		Videos: []taterLocalVideoIndex{old},
		Albums: []taterLocalMusicAlbumIndex{{ID: oldAlbumID}},
	}
	current := taterLocalLibraryIndex{
		Videos: []taterLocalVideoIndex{old, fresh},
		Albums: []taterLocalMusicAlbumIndex{{ID: oldAlbumID}, {ID: newAlbumID}},
		Files: []taterLocalLibraryFileIndex{
			{Key: "new", CategoryID: "movies", LibraryType: "movies", Path: "New.mkv"},
			{Key: "album", CategoryID: "music", LibraryType: "music", Path: "New Album/Track.flac"},
		},
	}
	state := autoArtworkState{Config: autoArtworkConfigFingerprint(cfg), Attempts: map[string]int64{
		"video:" + oldID: now.Unix(), "album:" + oldAlbumID: now.Unix(),
	}}
	require.NoError(t, writeTaterJSON(autoArtworkStatePath(cfg), state))
	state, videos, albums := autoArtworkSelections(cfg, previous, current, now)
	require.Equal(t, map[string]bool{newID: true}, videos)
	require.Equal(t, map[string]bool{newAlbumID: true}, albums)
	require.NoError(t, writeTaterJSON(autoArtworkStatePath(cfg), state))
	_, videos, albums = autoArtworkSelections(cfg, current, current, now.Add(time.Hour))
	require.Empty(t, videos)
	require.Empty(t, albums)
	_, videos, albums = autoArtworkSelections(cfg, current, current, now.Add(25*time.Hour))
	require.Equal(t, map[string]bool{oldID: true, newID: true}, videos)
	require.Equal(t, map[string]bool{oldAlbumID: true, newAlbumID: true}, albums)

	cfg.LocalMedia.TMDBAPIKey = "changed-key"
	_, videos, _ = autoArtworkSelections(cfg, current, current, now.Add(time.Hour))
	require.Equal(t, map[string]bool{oldID: true, newID: true}, videos)
}

func TestAutomaticScanFindsArtworkForNewMoviesAndShows(t *testing.T) {
	oldAPI, oldImages, oldClient := taterTMDBBaseURL, taterTMDBImageBaseURL, taterTMDBHTTPClient
	t.Cleanup(func() {
		taterTMDBBaseURL, taterTMDBImageBaseURL, taterTMDBHTTPClient = oldAPI, oldImages, oldClient
	})
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/3/search/movie":
			title := r.URL.Query().Get("query")
			id, year := 1, "2024"
			if title == "Next" {
				id, year = 3, "2025"
			}
			_, _ = fmt.Fprintf(w, `{"results":[{"id":%d,"title":%q,"release_date":%q,"poster_path":"/poster.jpg"}]}`, id, title, year+"-01-01")
		case "/3/search/tv":
			_, _ = w.Write([]byte(`{"results":[{"id":2,"name":"Series","first_air_date":"2023-01-01","poster_path":"/poster.jpg"}]}`))
		case "/3/movie/1":
			_, _ = w.Write([]byte(`{"id":1,"title":"Movie","release_date":"2024-01-01","poster_path":"/poster.jpg"}`))
		case "/3/movie/3":
			_, _ = w.Write([]byte(`{"id":3,"title":"Next","release_date":"2025-01-01","poster_path":"/poster.jpg"}`))
		case "/3/tv/2":
			_, _ = w.Write([]byte(`{"id":2,"name":"Series","first_air_date":"2023-01-01","poster_path":"/poster.jpg","backdrop_path":"/backdrop.jpg"}`))
		case "/3/tv/2/season/1":
			_, _ = w.Write([]byte(`{"id":20,"season_number":1,"poster_path":"/season.jpg","episodes":[{"episode_number":1,"still_path":"/still.jpg"}]}`))
		case "/image/poster.jpg", "/image/backdrop.jpg", "/image/season.jpg", "/image/still.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("\xff\xd8art\xff\xd9"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	taterTMDBBaseURL = provider.URL + "/3"
	taterTMDBImageBaseURL = provider.URL + "/image"
	taterTMDBHTTPClient = provider.Client()

	root, movies, shows := t.TempDir(), t.TempDir(), t.TempDir()
	enabled := true
	cfg := config.DefaultConfig(root)
	cfg.Metadata.RootPath = filepath.Join(root, "metadata")
	cfg.LocalMedia.Enabled = &enabled
	cfg.LocalMedia.TMDBEnabled = &enabled
	cfg.LocalMedia.TMDBAPIKey = "test-key"
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{
		{ID: "movies", Name: "Movies", LibraryType: "movies", Paths: []string{movies}, Enabled: &enabled},
		{ID: "shows", Name: "TV", LibraryType: "tv", Paths: []string{shows}, Enabled: &enabled},
	}
	showDir := filepath.Join(shows, "Series (2023)")
	require.NoError(t, os.MkdirAll(filepath.Join(showDir, "Season 01"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(movies, "Movie (2024).mkv"), []byte("movie"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(showDir, "Season 01", "Series S01E01.mkv"), []byte("episode"), 0600))
	request := taterLocalLibraryScanRequest{Incremental: true, ScrapeMissingArtwork: true}
	quiet := background.Playback(func() bool { return false })
	first, err := runLocalScan(context.Background(), cfg, request, quiet)
	require.NoError(t, err)
	require.Len(t, first.Videos, 2)
	for _, video := range first.Videos {
		require.True(t, video.HasArtwork, "missing artwork for %s", video.Title)
	}
	require.FileExists(t, filepath.Join(movies, "poster.jpg"))
	require.FileExists(t, filepath.Join(showDir, "poster.jpg"))
	require.FileExists(t, filepath.Join(showDir, "Season 01", "poster.jpg"))
	firstRequests := requests.Load()
	_, err = runLocalScan(context.Background(), cfg, request, quiet)
	require.NoError(t, err)
	require.Equal(t, firstRequests, requests.Load(), "unchanged media should not be looked up again")

	require.NoError(t, os.WriteFile(filepath.Join(movies, "Next (2025).mkv"), []byte("next"), 0600))
	third, err := runLocalScan(context.Background(), cfg, request, quiet)
	require.NoError(t, err)
	require.Len(t, third.Videos, 3)
	require.Greater(t, requests.Load(), firstRequests)
	require.FileExists(t, filepath.Join(movies, "Next (2025)-poster.jpg"))
}
