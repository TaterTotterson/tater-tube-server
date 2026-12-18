package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestOptimizerStopsAfterFirstFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell ffprobe fixture")
	}
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.Metadata.RootPath = root
	cfg.Transcoding.FFmpegPath = filepath.Join(root, "ffmpeg")
	cfg.LibraryOptimizer.Enabled, cfg.LibraryOptimizer.Automatic = boolPointer(true), boolPointer(true)
	cfg.LibraryOptimizer.TargetCodec = "hevc"
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "films", LibraryType: "movies", Paths: []string{root}}}
	require.NoError(t, os.WriteFile(filepath.Join(root, "ffprobe"), []byte(`#!/bin/sh
for arg do file="$arg"; done
printf '%s\n' "$file" >> "$(dirname "$0")/calls"
case "$file" in
  */Broken.mkv) echo "Invalid data found when processing input" >&2 ;;
  *) echo "Permission denied" >&2 ;;
esac
exit 1
`), 0755))

	file := func(name string) taterLocalLibraryFileIndex {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("video"), 0600))
		return taterLocalLibraryFileIndex{CategoryID: "films", LibraryType: "movies", Path: name, VideoCodec: "h264", SizeBytes: 5}
	}
	broken, locked := file("Broken.mkv"), file("Locked.mkv")
	idx := taterLocalLibraryIndex{Schema: taterLocalLibraryIndexSchema, GeneratedAt: time.Now(), Files: []taterLocalLibraryFileIndex{broken, broken, locked}}
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), idx))
	newServer := func() *Server {
		s := &Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}}
		s.libraryOptimizer = newLibraryOptimizerService(s)
		return s
	}
	s := newServer()
	s.libraryOptimizer.run(t.Context(), cfg, "", true)
	require.Equal(t, 2, s.libraryOptimizer.snapshot().Failed)
	require.Equal(t, automaticLibraryOptimizerFingerprint(cfg), s.libraryOptimizer.automaticFingerprint)
	require.Len(t, readLibraryOptimizerStore(cfg).Records, 2)
	s.libraryOptimizer.tryAutomatic(t.Context())
	require.False(t, s.libraryOptimizer.snapshot().Running)
	// A restart and a fresh scan invalidate the in-memory scan key only.
	idx.GeneratedAt = idx.GeneratedAt.Add(time.Hour)
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), idx))
	s = newServer()
	s.libraryOptimizer.tryAutomatic(t.Context())
	require.False(t, s.libraryOptimizer.snapshot().Running)
	require.Equal(t, 2, s.libraryOptimizer.snapshot().Analysis.PreviouslyFailed)
	s.libraryOptimizer.run(t.Context(), cfg, "", false)
	require.Zero(t, s.libraryOptimizer.snapshot().Total)
	require.Contains(t, s.libraryOptimizer.snapshot().Message, "Cleanup")
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(string(calls), "\n"))

	app := fiber.New()
	app.Get("/cleanup", s.handleLibraryCleanupList)
	app.Post("/cleanup/:id", s.handleLibraryCleanupAction)
	app.Post("/cleanup/:id/match", s.handleLibraryCleanupMatch)
	list := func(query string) []libraryCleanupFinding {
		t.Helper()
		var body struct {
			Data struct {
				Records []libraryCleanupFinding `json:"records"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(workspaceRequest(t, app, "GET", "/cleanup"+query, nil, nil, 200), &body))
		return body.Data.Records
	}
	require.Len(t, list(""), 2, "a real corruption finding must not be duplicated by the optimizer")
	damaged := list("?search=Broken")
	require.Len(t, damaged, 1)
	require.False(t, damaged[0].ReviewOnly)
	notices := list("?search=locked")
	require.Len(t, notices, 1)
	notice := notices[0]
	require.True(t, notice.ReviewOnly)
	require.Contains(t, notice.Evidence, "Permission denied")
	endpoint := "/cleanup/" + notice.ID
	for _, action := range []string{"quarantine", "delete", "replace"} {
		workspaceRequest(t, app, "POST", endpoint, map[string]string{"action": action, "confirmation": notice.ID}, nil, 404)
	}
	workspaceRequest(t, app, "POST", endpoint+"/match", nil, nil, 404)
	require.FileExists(t, notice.Path)
	workspaceRequest(t, app, "POST", endpoint, map[string]string{"action": "dismiss", "confirmation": notice.ID}, nil, 200)
	require.Len(t, list(""), 1)
	require.Len(t, list("?status=dismissed"), 1)

	s = newServer()
	require.NoError(t, s.libraryCleanup.load(cfg))
	require.Empty(t, s.libraryCleanup.optimizerNotices(cfg))
	analysis, err := s.libraryOptimizer.analyze()
	require.NoError(t, err)
	require.Zero(t, analysis.EligibleFiles, "dismissing a report does not retry a video")
	// A replacement, a new title or a new recipe must still be eligible.
	require.NoError(t, os.WriteFile(notice.Path, []byte("replacement copy"), 0600))
	idx.Files = append(idx.Files, file("New.mkv"))
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), idx))
	analysis, err = s.libraryOptimizer.analyze()
	require.NoError(t, err)
	require.Equal(t, 2, analysis.EligibleFiles)
	require.Equal(t, 1, analysis.PreviouslyFailed)
	cfg.LibraryOptimizer.TargetCodec = "av1"
	analysis, err = s.libraryOptimizer.analyze()
	require.NoError(t, err)
	require.Equal(t, 3, analysis.EligibleFiles)
	require.Zero(t, analysis.PreviouslyFailed)
}

func TestCleanupReflectsPreviousOptimizerFailures(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	path := filepath.Join(cfg.Metadata.RootPath, "Old.mkv")
	record := libraryOptimizerRecord{Path: path, Fingerprint: "original", Status: "failed", Message: "Not enough free space", UpdatedAt: time.Now()}
	history := libraryOptimizerStore{Records: map[string]libraryOptimizerRecord{path: record}}
	require.NoError(t, writeLibraryOptimizerStore(cfg, history))
	var store libraryCleanupStore
	require.NoError(t, store.load(cfg))
	require.Len(t, store.optimizerNotices(cfg), 1)
	record.Status = "completed"
	history.Records[path] = record
	require.NoError(t, writeLibraryOptimizerStore(cfg, history))
	require.Empty(t, store.optimizerNotices(cfg))
}
