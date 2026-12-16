package api

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/stretchr/testify/require"
)

func TestProcessingPlaybackTracksViewersEvenBetweenTransfers(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	server := &Server{streamTracker: tracker}
	require.False(t, server.processingPlaybackActive())
	reader := tracker.AddStream("Film", "Local", "Den", "127.0.0.1", "player", 10)
	a := nzbfilesystem.ActiveStream{PlayerID: "a", FilePath: "Film"}
	b := nzbfilesystem.ActiveStream{PlayerID: "b", FilePath: "Episode"}
	tracker.SetPlayerPlaybackPresence(a, true)
	tracker.SetPlayerPlaybackPresence(b, true)
	tracker.Remove(reader.ID)
	require.Zero(t, tracker.ActiveStreams(), "pool counts real readers only")
	require.True(t, server.processingPlaybackActive(), "players can still be watching buffered video")
	tracker.SetPlayerPlaybackPresence(a, false)
	require.True(t, server.processingPlaybackActive(), "the second player is still watching")
	tracker.SetPlayerPlaybackPresence(b, false)
	require.False(t, server.processingPlaybackActive())
	b.LastActivity = time.Now().Add(-playerPlaybackPresenceWindow)
	tracker.playbackPresences.Store("b", b)
	require.False(t, server.processingPlaybackActive(), "expired heartbeats must not hold the queue")
}

func TestProcessingPlaybackRecognizesTubeTV(t *testing.T) {
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	s := &Server{streamTracker: tracker}
	record := nzbfilesystem.ActiveStream{ID: "station", PlayerID: "tv", Source: "Tube TV", Status: "Streaming", FilePath: "CH 01"}
	record.LastActivity = time.Now().Add(-recentPlaybackActivityWindow)
	tracker.RecordPlayback(record)
	require.False(t, s.processingPlaybackActive())
	record.LastActivity = time.Now()
	tracker.RecordPlayback(record)
	require.True(t, s.processingPlaybackActive(), "HLS requests do not keep a transfer open")
	require.True(t, newTaterSeekPreviewService(s).playbackActive())
	record.Status = "Completed"
	tracker.RecordPlayback(record)
	require.False(t, s.processingPlaybackActive())
}

func TestMarkerPlaybackInterruptRetriesSameFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Movie.mkv")
	require.NoError(t, os.WriteFile(path, []byte("video"), 0600))
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = filepath.Join(root, "ffmpeg")
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", LibraryType: "movies", Name: "Movies", Paths: []string{root}, Enabled: boolPtr(true)}}
	index := taterLocalLibraryIndex{Files: []taterLocalLibraryFileIndex{{CategoryID: "movies", LibraryType: "movies", Path: "Movie.mkv", DurationSeconds: 120}}}
	require.NoError(t, os.WriteFile(filepath.Join(root, "ffprobe"), []byte(`#!/bin/sh
echo '{"streams":[{"codec_type":"video"}],"chapters":[],"format":{"duration":"120"}}'
`), 0755))
	require.NoError(t, os.WriteFile(cfg.Transcoding.FFmpegPath, []byte(`#!/bin/sh
if [ ! -f "$0.started" ]; then
 touch "$0.started"
 exec sleep 15
fi
touch "$0.retried"
`), 0755))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var playing, paused atomic.Bool
	var failures atomic.Int32
	coordinator := newTaterProcessingCoordinator()
	type result struct {
		summary taterMediaMarkerScanSummary
		err     error
	}
	done := make(chan result, 1)
	go func() {
		summary, err := scanTaterMediaMarkersWithOptions(ctx, cfg, &index, taterMediaMarkerScanOptions{
			PlaybackActive: playing.Load, PlaybackWaiting: paused.Store,
			TryStartProcessing: coordinator.tryStartMarker, FinishProcessing: coordinator.finishMarker,
			RecordFailure: func(taterMediaMarkerScanJob, error) { failures.Add(1) },
		}, nil)
		done <- result{summary, err}
	}()
	require.Eventually(t, func() bool { _, err := os.Stat(cfg.Transcoding.FFmpegPath + ".started"); return err == nil }, 3*time.Second, 20*time.Millisecond)
	playing.Store(true)
	require.Eventually(t, func() bool { return paused.Load() && coordinator.activeMarkerCount() == 0 }, 4*time.Second, 20*time.Millisecond)
	require.NoFileExists(t, cfg.Transcoding.FFmpegPath+".retried")
	require.NoFileExists(t, taterMediaMarkerSidecarPath(path))
	playing.Store(false)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, 1, r.summary.Processed)
		require.Equal(t, 1, r.summary.Sidecars)
		require.Zero(t, r.summary.Failed)
		require.Zero(t, failures.Load())
		require.FileExists(t, taterMediaMarkerSidecarPath(path))
		require.Zero(t, coordinator.activeMarkerCount())
	case <-time.After(5 * time.Second):
		t.Fatal("analysis did not resume after playback")
	}
}

func TestProcessingPlaybackPreferencesAndLinkExpiry(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	server := &Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}}
	server.config.Processor = true
	link := &server.processorWorkspace
	link.playback = true
	link.lastContact = time.Now()
	link.lastLink.Pause = true
	opt := newLibraryOptimizerService(server)
	snapshot := cfg.DeepCopy()
	require.True(t, server.pauseMarkersForPlayback())
	require.True(t, opt.pauseForPlayback(snapshot))
	cfg.MediaMarkers.PauseDuringPlayback = boolPtr(false)
	require.False(t, server.pauseMarkersForPlayback())
	require.True(t, opt.pauseForPlayback(snapshot))
	cfg.LibraryOptimizer.PauseDuringPlayback = boolPtr(false)
	require.False(t, opt.pauseForPlayback(snapshot), "the current pause preference wins over a long-running job's snapshot")
	cfg.MediaMarkers.PauseDuringPlayback = boolPtr(true)
	link.lastLink.Pause = false
	require.False(t, server.pauseMarkersForPlayback())
	link.lastLink.Pause = true
	link.lastContact = time.Now().Add(-processorReportExpiry)
	require.False(t, server.pauseMarkersForPlayback(), "a stale remote report must not block work forever")
}

func TestMarkerPlaybackGatesManualAndAutomaticPreparation(t *testing.T) {
	root := t.TempDir()
	cfg := config.DefaultConfig(root)
	cfg.LocalMedia.Enabled = boolPtr(true)
	cfg.LocalMedia.Categories = []config.LocalMediaCategory{{ID: "movies", LibraryType: "movies", Name: "Movies", Paths: []string{root}, Enabled: boolPtr(true)}}
	index := taterLocalLibraryIndex{Schema: taterLocalLibraryIndexSchema, Files: []taterLocalLibraryFileIndex{{Key: "test", CategoryID: "movies", LibraryType: "movies", Path: "missing.mkv"}}}
	require.NoError(t, writeTaterJSON(taterLocalLibraryIndexPath(cfg), index))
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	server := &Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}, streamTracker: tracker, processingCoordinator: newTaterProcessingCoordinator()}
	service := newTaterMediaMarkerService(server)
	player := nzbfilesystem.ActiveStream{PlayerID: "bedroom"}
	tracker.SetPlayerPlaybackPresence(player, true)
	// A missing file would produce an immediate failure if preparation ran.
	done := make(chan struct{})
	go func() { defer close(done); service.scan(t.Context(), cfg, true, nil) }()
	require.Eventually(t, func() bool { return service.snapshot().WaitingPlayback }, 2*time.Second, 10*time.Millisecond)
	require.Zero(t, service.snapshot().Failed)
	require.Zero(t, server.processingCoordinator.activeMarkerCount())
	tracker.SetPlayerPlaybackPresence(player, false)
	select {
	case <-done:
		require.Equal(t, 1, service.snapshot().Failed)
	case <-time.After(5 * time.Second):
		t.Fatal("queue did not resume")
	}
	tracker.SetPlayerPlaybackPresence(player, true)
	defer tracker.SetPlayerPlaybackPresence(player, false)
	manual := make(chan error, 1)
	go func() { _, err := server.runTaterMediaMarkerScan(cfg); manual <- err }()
	require.Eventually(t, func() bool {
		return server.getTaterLocalLibraryScanStatusWithMonitor(cfg).Message == "Paused while Tater Tube playback is active"
	}, 2*time.Second, 20*time.Millisecond)
	tracker.SetPlayerPlaybackPresence(player, false)
	select {
	case err := <-manual:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("manual scan did not resume")
	}
}

func TestOptimizerSuspendsAndContinuesSameEncoder(t *testing.T) {
	if !taterProcessSuspensionSupported() {
		t.Skip("process suspension unavailable")
	}
	cfg := config.DefaultConfig(t.TempDir())
	cfg.Transcoding.FFmpegPath = filepath.Join(t.TempDir(), "ffmpeg")
	// The controlled child writes a progress counter and exits on request.
	require.NoError(t, os.WriteFile(cfg.Transcoding.FFmpegPath, []byte(`#!/bin/sh
echo start >> "$0.starts"
while [ ! -f "$0.finish" ]; do
 echo work >> "$0.progress"
 sleep 0.1
done
echo done
`), 0755))
	tracker := NewStreamTracker(nil)
	defer tracker.Stop()
	service := newLibraryOptimizerService(&Server{config: DefaultConfig(), configManager: &mockConfigManager{cfg: cfg}, streamTracker: tracker})
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	type result struct {
		output []byte
		err    error
	}
	done := make(chan result, 1)
	go func() { out, err := service.runEncoder(ctx, cfg, nil); done <- result{out, err} }()
	require.Eventually(t, func() bool { _, err := os.Stat(cfg.Transcoding.FFmpegPath + ".progress"); return err == nil }, 2*time.Second, 10*time.Millisecond)
	player := nzbfilesystem.ActiveStream{PlayerID: "paired"}
	tracker.SetPlayerPlaybackPresence(player, true)
	require.Eventually(t, func() bool { return service.snapshot().WaitingPlayback }, 5*time.Second, 20*time.Millisecond)
	info, err := os.Stat(cfg.Transcoding.FFmpegPath + ".progress")
	require.NoError(t, err)
	require.Never(t, func() bool {
		next, err := os.Stat(cfg.Transcoding.FFmpegPath + ".progress")
		return err != nil || next.Size() != info.Size()
	}, 400*time.Millisecond, 40*time.Millisecond)
	require.NoError(t, os.WriteFile(cfg.Transcoding.FFmpegPath+".finish", nil, 0600))
	tracker.SetPlayerPlaybackPresence(player, false)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, "done\n", string(r.output))
		starts, err := os.ReadFile(cfg.Transcoding.FFmpegPath + ".starts")
		require.NoError(t, err)
		require.Equal(t, "start\n", string(starts))
	case <-time.After(5 * time.Second):
		t.Fatal("suspended encoder did not resume")
	}
}
