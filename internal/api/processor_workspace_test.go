package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func workspaceRequest(t *testing.T, app *fiber.App, method, path string, body any, headers map[string]string, status int) []byte {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	request := httptest.NewRequest(method, path, bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := app.Test(request, 15000)
	require.NoError(t, err)
	defer response.Body.Close()
	result, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, status, response.StatusCode, "%s", result)
	return result
}

func TestProcessingNodePairReportAndRevoke(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	server := &Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}}
	app := fiber.New()
	app.Post("/nodes", server.handleCreateProcessingNode)
	app.Get("/nodes", server.handleProcessingNodes)
	app.Post("/reports", server.handleProcessingNodeReport)
	app.Delete("/nodes/:id", server.handleRevokeProcessingNode)
	var paired struct {
		Data struct{ ID, Token string }
	}
	body := workspaceRequest(t, app, "POST", "/nodes", map[string]string{"name": "Media PC"}, nil, 200)
	require.NoError(t, json.Unmarshal(body, &paired))
	require.Len(t, paired.Data.Token, 64)
	// The registration must survive a restart. The token is never returned by the status API.
	server.processorWorkspace.nodes = nil
	report := processorReport{Jobs: []processorJobSummary{{Name: "Seek Previews", State: "scanning", Queued: 4}}}
	workspaceRequest(t, app, "POST", "/reports", report, nil, 401)
	headers := map[string]string{"Authorization": "Bearer " + paired.Data.Token}
	server.streamTracker = NewStreamTracker(nil)
	defer server.streamTracker.Stop()
	player := nzbfilesystem.ActiveStream{PlayerID: "buffered"}
	for _, playing := range []bool{true, false} {
		server.streamTracker.SetPlayerPlaybackPresence(player, playing)
		var reply struct {
			Data struct {
				Active bool `json:"playback_active"`
			}
		}
		response := workspaceRequest(t, app, "POST", "/reports", report, headers, 200)
		require.NoError(t, json.Unmarshal(response, &reply))
		require.Equal(t, playing, reply.Data.Active)
	}
	var list struct{ Data []processingNode }
	body = workspaceRequest(t, app, "GET", "/nodes", nil, nil, 200)
	require.NoError(t, json.Unmarshal(body, &list))
	require.Len(t, list.Data, 1)
	assert.True(t, list.Data[0].Online)
	assert.Equal(t, 4, list.Data[0].Jobs[0].Queued)
	assert.Empty(t, list.Data[0].TokenHash)
	assert.NotContains(t, string(body), paired.Data.Token)
	workspaceRequest(t, app, "DELETE", "/nodes/"+paired.Data.ID, nil, nil, 200)
	workspaceRequest(t, app, "POST", "/reports", report, headers, 401)
}

func TestLibraryCleanupRefusesReplacementAndQuarantinesMatchedOriginal(t *testing.T) {
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", LibraryType: "movies", Paths: []string{root}}}
	server := &Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}, processingCoordinator: newTaterProcessingCoordinator()}
	app := fiber.New()
	app.Post("/cleanup/:id", server.handleLibraryCleanupAction)
	video := filepath.Join(root, "Movie.mkv")
	require.NoError(t, os.WriteFile(video, []byte("original file"), 0600))
	file := taterLocalLibraryFileIndex{CategoryID: "movies", LibraryType: "movies", Path: filepath.Base(video)}
	initial, err := os.Stat(video)
	require.NoError(t, err)
	server.recordLibraryCleanupFailure(cfg, file, video, "Breaks & Credits", "CUDA_ERROR_NO_DEVICE", initial)
	assert.Empty(t, server.libraryCleanup.records)
	server.recordLibraryCleanupFailure(cfg, file, video, "Breaks & Credits", "Invalid data found when processing input", initial)
	require.Len(t, server.libraryCleanup.records, 1)
	var finding libraryCleanupFinding
	for _, row := range server.libraryCleanup.records {
		finding = row
	}
	action := map[string]string{"action": "quarantine", "confirmation": finding.ID}
	workspaceRequest(t, app, "POST", "/cleanup/"+finding.ID, action, map[string]string{"Origin": "https://unrelated.test"}, 403)
	require.NoError(t, os.WriteFile(video, []byte("newer version"), 0600))
	require.NoError(t, os.Chtimes(video, initial.ModTime(), initial.ModTime()))
	workspaceRequest(t, app, "POST", "/cleanup/"+finding.ID, action, nil, 409)
	require.NoError(t, os.WriteFile(video, []byte("original file"), 0600))
	require.NoError(t, os.Chtimes(video, initial.ModTime(), initial.ModTime()))
	workspaceRequest(t, app, "POST", "/cleanup/"+finding.ID, action, nil, 200)
	record := server.libraryCleanup.records[finding.ID]
	assert.Equal(t, "quarantined", record.Status)
	assert.NoFileExists(t, video)
	preserved, err := os.ReadFile(record.QuarantinePath)
	require.NoError(t, err)
	assert.Equal(t, "original file", string(preserved))
}

func TestLibraryCleanupRadarrRescansBeforeTargetedSearch(t *testing.T) {
	video := filepath.Join(t.TempDir(), "Movies", "Sample", "Sample.mkv")
	var mu sync.Mutex
	var commands []string
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/movie":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "title": "Sample", "path": filepath.Dir(video)}})
		case "/api/v3/moviefile":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 31, "path": video, "size": 100}})
		case "/api/v3/command":
			var request struct {
				Name     string  `json:"name"`
				MovieID  int64   `json:"movieId"`
				MovieIDs []int64 `json:"movieIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request.Name == "RescanMovie" {
				assert.Equal(t, int64(7), request.MovieID)
			} else {
				assert.Equal(t, []int64{7}, request.MovieIDs)
			}
			mu.Lock()
			commands = append(commands, request.Name)
			mu.Unlock()
			_, _ = io.WriteString(w, `{"id":1,"status":"completed"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer manager.Close()

	cfg := config.DefaultConfig()
	cfg.Arrs.RadarrInstances = []config.ArrsInstanceConfig{{Name: "Local", URL: manager.URL, APIKey: "fixture"}}
	finding := libraryCleanupFinding{Path: video, LibraryType: "movies", Size: 100}
	match, err := matchLibraryCleanupManager(t.Context(), cfg, finding)
	require.NoError(t, err)
	assert.Equal(t, "Radarr · Local", match.name)
	require.NoError(t, match.search(t.Context()))
	mu.Lock()
	assert.Equal(t, []string{"RescanMovie", "MoviesSearch"}, commands)
	mu.Unlock()
	finding.Size++
	_, err = matchLibraryCleanupManager(t.Context(), cfg, finding)
	require.Error(t, err)
}

func TestLibraryCleanupSonarrMatchesEpisodesByFileID(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "Shows", "Sample")
	video := filepath.Join(directory, "Season 1", "Sample.mkv")
	var mu sync.Mutex
	var episodeIDs []int64
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/series":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "title": "Sample", "path": directory}})
		case "/api/v3/episodeFile":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 31, "relativePath": "Season 1/Sample.mkv", "size": 100}})
		case "/api/v3/episode":
			_, _ = io.WriteString(w, `[{"id":9,"episodeFileId":31},{"id":10,"episodeFileId":32},{"id":11,"episodeFileId":31}]`)
		case "/api/v3/command":
			var command struct {
				Name       string  `json:"name"`
				SeriesID   int64   `json:"seriesId"`
				EpisodeIDs []int64 `json:"episodeIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&command); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if command.Name == "RescanSeries" {
				assert.Equal(t, int64(7), command.SeriesID)
			} else if command.Name == "EpisodeSearch" {
				mu.Lock()
				episodeIDs = command.EpisodeIDs
				mu.Unlock()
			}
			_, _ = io.WriteString(w, `{"id":1,"status":"completed"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer manager.Close()

	cfg := config.DefaultConfig()
	cfg.Arrs.SonarrInstances = []config.ArrsInstanceConfig{{Name: "Local", URL: manager.URL, APIKey: "fixture"}}
	match, err := matchLibraryCleanupManager(t.Context(), cfg, libraryCleanupFinding{Path: video, LibraryType: "tv", Size: 100})
	require.NoError(t, err)
	assert.Equal(t, "Sonarr · Local", match.name)
	require.NoError(t, match.search(t.Context()))
	mu.Lock()
	assert.Equal(t, []int64{9, 11}, episodeIDs)
	mu.Unlock()
}
