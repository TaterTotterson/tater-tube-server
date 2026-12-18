package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
)

const cleanupQuarantineDirectory = ".tater-cleanup-quarantine"

type libraryCleanupStore struct {
	mu                sync.Mutex
	path              string
	records           map[string]libraryCleanupFinding
	optimizerInfo     os.FileInfo
	optimizerFailures map[string]libraryCleanupFinding
}

type libraryCleanupFinding struct {
	ID             string    `json:"id"`
	Path           string    `json:"path"`
	CategoryID     string    `json:"category_id"`
	LibraryType    string    `json:"library_type"`
	SourceIndex    int       `json:"source_index"`
	RelativePath   string    `json:"relative_path"`
	Task           string    `json:"task"`
	Evidence       string    `json:"evidence"`
	Size           int64     `json:"size"`
	ModifiedNS     int64     `json:"modified_ns"`
	Fingerprint    string    `json:"fingerprint"`
	DetectedAt     time.Time `json:"detected_at"`
	Status         string    `json:"status"`
	QuarantinePath string    `json:"quarantine_path,omitempty"`
	Manager        string    `json:"manager,omitempty"`
	ReviewOnly     bool      `json:"review_only,omitempty"`
}

func (store *libraryCleanupStore) load(cfg *config.Config) error {
	path := filepath.Join(taterLocalLibraryDataDir(cfg), "library-cleanup.json")
	if path == store.path && store.records != nil {
		return nil
	}
	records := map[string]libraryCleanupFinding{}
	if err := readProcessorState(path, &records); err != nil {
		return err
	}
	if records == nil {
		records = map[string]libraryCleanupFinding{}
	}
	store.path, store.records = path, records
	store.optimizerInfo, store.optimizerFailures = nil, nil
	return nil
}

func (store *libraryCleanupStore) save(finding libraryCleanupFinding) error {
	old, exists := store.records[finding.ID]
	store.records[finding.ID] = finding
	if err := writeTaterJSON(store.path, store.records); err != nil {
		if exists {
			store.records[finding.ID] = old
		} else {
			delete(store.records, finding.ID)
		}
		return err
	}
	store.optimizerInfo = nil
	return nil
}

// A failed encode may only mean that the disk is full. Derive review-only
// notices from the latest optimizer history, including pre-upgrade failures.
// A successful run clears its notice. Cache the result between dashboard polls.
// The caller holds store.mu.
func (store *libraryCleanupStore) optimizerNotices(cfg *config.Config) map[string]libraryCleanupFinding {
	info, err := os.Stat(libraryOptimizerStatePath(cfg))
	if err != nil {
		return nil
	}
	if old := store.optimizerInfo; old != nil && os.SameFile(info, old) && old.Size() == info.Size() && old.ModTime().Equal(info.ModTime()) {
		return store.optimizerFailures
	}
	reported := make(map[string]time.Time)
	open := make(map[string]bool)
	for _, finding := range store.records {
		if finding.Status == "review" {
			open[finding.Path] = true
		}
		if finding.DetectedAt.After(reported[finding.Path]) {
			reported[finding.Path] = finding.DetectedAt
		}
	}
	notices := make(map[string]libraryCleanupFinding)
	for _, record := range readLibraryOptimizerStore(cfg).Records {
		if record.Status != "failed" || record.Path == "" || open[record.Path] {
			continue
		}
		if at, ok := reported[record.Path]; ok && !at.Before(record.UpdatedAt) {
			continue
		}
		digest := sha256.Sum256([]byte("optimizer\x00" + record.Path + "\x00" + record.Fingerprint))
		id := hex.EncodeToString(digest[:16])
		if _, found := store.records[id]; found {
			continue
		}
		notices[id] = libraryCleanupFinding{
			ID: id, Path: record.Path, Task: "Library Optimization", Evidence: record.Message,
			Size: record.OriginalBytes, DetectedAt: record.UpdatedAt, Status: "review", ReviewOnly: true,
		}
	}
	store.optimizerInfo, store.optimizerFailures = info, notices
	return notices
}

func cleanupMediaEvidence(message string) bool {
	message = strings.ToLower(message)
	for _, infrastructure := range []string{"permission denied", "input/output error", "no such file", "resource temporarily unavailable",
		"device lost", "cannot allocate memory", "cuda_error", "driver", "signal:", "error opening encoder", "unable to open encoder"} {
		if strings.Contains(message, infrastructure) {
			return false
		}
	}
	for _, corruption := range []string{"invalid data found when processing input", "error while decoding", "error submitting packet to decoder",
		"corrupt decoded frame", "packet corrupt", "moov atom not found", "ebml header parsing failed", "invalid nal unit",
		"restart header not present", "invalid frame marker", "unexpected end of file", "truncated packet"} {
		if strings.Contains(message, corruption) {
			return true
		}
	}
	return false
}

func (s *Server) recordLibraryCleanupFailure(cfg *config.Config, file taterLocalLibraryFileIndex, path, task, evidence string, initial os.FileInfo) {
	if !cleanupMediaEvidence(evidence) || !filepath.IsAbs(path) {
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() ||
		(initial != nil && (!os.SameFile(initial, info) || info.Size() != initial.Size() || !info.ModTime().Equal(initial.ModTime()))) {
		return
	}
	store := &s.libraryCleanup
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.load(cfg); err != nil {
		slog.Warn("Unable to read Library Cleanup findings", "error", err)
		return
	}
	fingerprint, err := taterMediaSampleFingerprint(path, info.Size())
	if err != nil {
		return
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return
	}
	digest := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%s", path, info.ModTime().UnixNano(), fingerprint))
	id := hex.EncodeToString(digest[:16])
	if _, exists := store.records[id]; exists {
		return
	}
	if len(evidence) > 750 {
		evidence = strings.ToValidUTF8(evidence[:750], "") + "…"
	}
	finding := libraryCleanupFinding{
		ID: id, Path: path, CategoryID: file.CategoryID, LibraryType: file.LibraryType,
		SourceIndex: file.SourceIndex, RelativePath: file.Path, Task: task, Evidence: evidence,
		Size: info.Size(), ModifiedNS: info.ModTime().UnixNano(), Fingerprint: fingerprint,
		DetectedAt: time.Now().UTC(), Status: "review",
	}
	if err := store.save(finding); err != nil {
		slog.Warn("Unable to record a Library Cleanup finding", "error", err)
	}
}

func (s *Server) handleLibraryCleanupList(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	store := &s.libraryCleanup
	store.mu.Lock()
	defer store.mu.Unlock()
	cfg := s.configManager.GetConfig()
	if err := store.load(cfg); err != nil {
		return RespondInternalError(c, "Unable to read Library Cleanup", err.Error())
	}
	status, search := c.Query("status", "review"), strings.ToLower(strings.TrimSpace(c.Query("search")))
	result := []libraryCleanupFinding{}
	count := 0
	for _, group := range []map[string]libraryCleanupFinding{store.records, store.optimizerNotices(cfg)} {
		for _, finding := range group {
			if finding.Status == "review" {
				count++
			}
			if (status == "all" || finding.Status == status) &&
				(search == "" || strings.Contains(strings.ToLower(finding.Path), search)) {
				finding.Fingerprint = ""
				result = append(result, finding)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].DetectedAt.After(result[j].DetectedAt) })
	total := len(result)
	limit := min(100, max(1, c.QueryInt("limit", 30)))
	start := min(total, max(0, c.QueryInt("offset")))
	end := min(total, start+limit)
	return RespondSuccess(c, fiber.Map{"records": result[start:end], "total": total, "review": count,
		"has_managers": len(cfg.Arrs.RadarrInstances)+len(cfg.Arrs.SonarrInstances) > 0})
}

func cleanupOpenSource(cfg *config.Config, finding libraryCleanupFinding) (*os.Root, os.FileInfo, error) {
	category, ok := taterLocalMediaCategory(cfg, finding.CategoryID)
	if !ok {
		return nil, nil, errors.New("the finding's library is no longer enabled")
	}
	roots := taterLocalMediaCategoryPaths(category)
	if finding.SourceIndex < 0 || finding.SourceIndex >= len(roots) || !filepath.IsLocal(finding.RelativePath) {
		return nil, nil, errors.New("the finding's source folder is no longer configured")
	}
	path, err := safeLocalPath(roots[finding.SourceIndex], finding.RelativePath)
	if err != nil || path != finding.Path || !optimizerSupportedPath(path) {
		return nil, nil, errors.New("the finding's library path has changed")
	}
	// Root operations refuse to follow a symlink beyond the configured folder,
	// even if somebody moves symlinks while this request is in flight.
	root, err := os.OpenRoot(roots[finding.SourceIndex])
	if err != nil {
		return nil, nil, err
	}
	info, err := root.Lstat(finding.RelativePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() != finding.Size || info.ModTime().UnixNano() != finding.ModifiedNS {
		root.Close()
		return nil, nil, errors.New("the source is missing or has changed since it was flagged")
	}
	file, err := root.Open(finding.RelativePath)
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	opened, statErr := file.Stat()
	fingerprint, hashErr := taterMediaSampleFingerprintFromReader(file, info.Size())
	file.Close()
	if statErr != nil || hashErr != nil || !os.SameFile(info, opened) || fingerprint != finding.Fingerprint {
		root.Close()
		return nil, nil, errors.New("the source no longer matches the flagged file")
	}
	return root, info, nil
}

func (s *Server) handleLibraryCleanupMatch(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	cfg := s.configManager.GetConfig()
	store := &s.libraryCleanup
	store.mu.Lock()
	if err := store.load(cfg); err != nil {
		store.mu.Unlock()
		return RespondInternalError(c, "Unable to read Library Cleanup", err.Error())
	}
	finding, found := store.records[c.Params("id")]
	store.mu.Unlock()
	if !found || finding.Status != "review" {
		return RespondNotFound(c, "Library Cleanup finding", "")
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 12*time.Second)
	defer cancel()
	manager, err := matchLibraryCleanupManager(ctx, cfg, finding)
	if err != nil {
		return RespondConflict(c, "Replacement match unavailable", err.Error())
	}
	return RespondSuccess(c, fiber.Map{"manager": manager.name, "title": manager.title, "match_key": manager.key})
}

func (s *Server) handleLibraryCleanupAction(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	var request struct {
		Action       string `json:"action"`
		Confirmation string `json:"confirmation"`
		MatchKey     string `json:"match_key,omitempty"`
	}
	if c.BodyParser(&request) != nil || request.Confirmation != c.Params("id") {
		return RespondValidationError(c, "Confirm the selected finding to continue", "")
	}
	switch request.Action {
	case "dismiss", "quarantine", "delete", "replace":
	default:
		return RespondValidationError(c, "Choose a supported cleanup action", "")
	}

	cfg := s.configManager.GetConfig()
	store := &s.libraryCleanup
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := store.load(cfg); err != nil {
		return RespondInternalError(c, "Unable to read Library Cleanup", err.Error())
	}
	finding, found := store.records[c.Params("id")]
	// Only dismissed notices enter store.records. They can never authorize
	// a file operation or replacement match.
	if !found && request.Action == "dismiss" {
		finding, found = store.optimizerNotices(cfg)[c.Params("id")]
	}
	if !found || finding.Status != "review" {
		return RespondNotFound(c, "Open Library Cleanup finding", "")
	}
	if request.Action == "dismiss" {
		finding.Status = "dismissed"
		if err := store.save(finding); err != nil {
			return RespondInternalError(c, "Unable to dismiss the finding", err.Error())
		}
		return RespondSuccess(c, finding)
	}
	if s.processingPlaybackActive() {
		return RespondConflict(c, "Wait for playback to stop before moving or deleting the file", "")
	}

	var manager libraryCleanupManager
	if request.Action == "replace" {
		ctx, cancel := context.WithTimeout(c.UserContext(), 12*time.Second)
		defer cancel()
		var err error
		manager, err = matchLibraryCleanupManager(ctx, cfg, finding)
		if err != nil {
			return RespondConflict(c, "Replacement match unavailable", err.Error())
		}
		if manager.key != request.MatchKey {
			return RespondConflict(c, "Find and confirm the current replacement match", "")
		}
	}

	coordinator := s.processingCoordinator
	if !coordinator.reserveOptimizer() {
		return RespondConflict(c, "Wait for Library Optimization to finish", "")
	}
	defer func() {
		if coordinator != nil {
			coordinator.releaseOptimizer()
		}
	}()
	if coordinator.hasActiveAnalysis() {
		return RespondConflict(c, "Wait for the current media analysis to finish", "")
	}
	if s.processingPlaybackActive() {
		return RespondConflict(c, "Wait for playback to stop before moving or deleting the file", "")
	}
	root, source, err := cleanupOpenSource(cfg, finding)
	if err != nil {
		return RespondConflict(c, "The file could not be verified", err.Error())
	}
	defer root.Close()

	qDir := filepath.Join(filepath.Dir(finding.RelativePath), cleanupQuarantineDirectory)
	if err := root.Mkdir(qDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return RespondInternalError(c, "Unable to create the quarantine folder", err.Error())
	}
	qInfo, err := root.Lstat(qDir)
	if err != nil || !qInfo.IsDir() {
		return RespondConflict(c, "The quarantine folder is unavailable", "")
	}
	if err := root.Mkdir(filepath.Join(qDir, finding.ID), 0700); err != nil {
		return RespondConflict(c, "A quarantine operation already exists for this version of the file", err.Error())
	}
	staged := filepath.Join(qDir, finding.ID, "original.quarantined")
	if err := root.Rename(finding.RelativePath, staged); err != nil {
		_ = root.Remove(filepath.Dir(staged))
		return RespondConflict(c, "Unable to move the file", err.Error())
	}
	restore := func() {
		// Link creation refuses to overwrite a new file installed at the source.
		if err := root.Link(staged, finding.RelativePath); err == nil {
			_ = root.Remove(staged)
			_ = root.Remove(filepath.Dir(staged))
		}
	}
	moved, err := root.Lstat(staged)
	if err != nil || !os.SameFile(source, moved) || source.Size() != moved.Size() || !source.ModTime().Equal(moved.ModTime()) {
		restore()
		return RespondConflict(c, "The file changed while it was being moved", "")
	}
	finding.Status = "quarantined"
	finding.QuarantinePath = filepath.Join(filepath.Dir(finding.Path), cleanupQuarantineDirectory, finding.ID, "original.quarantined")
	finding.Manager = manager.name
	if err := store.save(finding); err != nil {
		restore()
		return RespondInternalError(c, "Unable to record the quarantine operation", err.Error())
	}
	select {
	case s.localLibraryScanWake <- struct{}{}:
	default:
	}

	switch request.Action {
	case "delete":
		if err := root.Remove(staged); err != nil {
			return RespondInternalError(c, "The file was quarantined and could not be permanently deleted", err.Error())
		}
		_ = root.Remove(filepath.Dir(staged))
		finding.Status, finding.QuarantinePath = "deleted", ""
	case "replace":
		coordinator.releaseOptimizer()
		coordinator = nil
		ctx, cancel := context.WithTimeout(c.UserContext(), 45*time.Second)
		defer cancel()
		if err := manager.search(ctx); err != nil {
			return RespondConflict(c, "The file is quarantined. The replacement search could not be confirmed", err.Error())
		}
		finding.Status = "replacement requested"
	}
	if err := store.save(finding); err != nil {
		return RespondInternalError(c, "Unable to record the cleanup result", err.Error())
	}
	finding.Fingerprint = ""
	return RespondSuccess(c, finding)
}
