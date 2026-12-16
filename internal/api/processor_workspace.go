package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/auth"
	"github.com/TaterTotterson/tater-tube-server/internal/background"
	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/version"
	"github.com/gofiber/fiber/v2"
)

const (
	processorReportInterval = 10 * time.Second
	processorReportExpiry   = 45 * time.Second
)

type processorWorkspace struct {
	policy           atomic.Pointer[processorPolicy]
	mu               sync.Mutex
	lastLink         processorLink
	lastContact      time.Time
	playback         bool
	linkStatus       string
	nodes            map[string]processingNode
	lastNodeSave     time.Time
	lifetimeModified time.Time
	lifetime         libraryOptimizerLifetimeStats
}

type processorPolicy struct {
	Paused     bool `json:"paused"`
	MarkerJobs int  `json:"marker_jobs"`
}

type processorLink struct {
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
	Pause bool   `json:"pause_during_playback"`
}

type processorJobSummary struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	File      string `json:"file,omitempty"`
	Message   string `json:"message,omitempty"`
	Running   bool   `json:"running"`
	Completed int    `json:"completed"`
	Queued    int    `json:"queued"`
	Failed    int    `json:"failed"`
	Processed int    `json:"processed"`
	Total     int    `json:"total"`
}

type processorReport struct {
	Version      string                        `json:"version"`
	Jobs         []processorJobSummary         `json:"jobs"`
	Savings      libraryOptimizerLifetimeStats `json:"savings"`
	Files        int                           `json:"files"`
	LibraryBytes int64                         `json:"library_bytes"`
	Codecs       map[string]int                `json:"codecs,omitempty"`
}

type processingNode struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash,omitempty"`
	LastSeen  time.Time `json:"last_seen"`
	Online    bool      `json:"online"`
	processorReport
}

func (s *Server) handleWorkspaceRole(c *fiber.Ctx) error {
	role := "server"
	if s.config.Processor {
		role = "processor"
	}
	return RespondSuccess(c, fiber.Map{"role": role, "version": version.Version})
}

func (s *Server) workspaceAdmin(c *fiber.Ctx) bool {
	if !s.isAdminOrLoginDisabled(auth.GetUserFromContext(c)) {
		_ = RespondForbidden(c, "Administrator access required", "")
		return false
	}
	// The dashboard also supports passwordless LAN access. Prevent cross-origin
	// pages from issuing destructive requests through a user's browser.
	if origin := c.Get("Origin"); origin != "" && c.Method() != fiber.MethodGet {
		source, err := url.Parse(origin)
		if err != nil || (source.Scheme != "http" && source.Scheme != "https") ||
			!strings.EqualFold(source.Host, string(c.Context().Host())) {
			_ = RespondForbidden(c, "Open this operation from the Tater Tube dashboard", "")
			return false
		}
	}
	return true
}

func readProcessorState[T any](path string, target *T) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func (s *Server) processorPolicyPath() string {
	return filepath.Join(taterLocalLibraryDataDir(s.configManager.GetConfig()), "processor-policy.json")
}

func (s *Server) processorPolicy() processorPolicy {
	if policy := s.processorWorkspace.policy.Load(); policy != nil {
		return *policy
	}
	return processorPolicy{MarkerJobs: 1}
}

func (s *Server) processingQueuePaused() bool {
	return s.config != nil && s.config.Processor && s.processorPolicy().Paused
}

func (s *Server) handleProcessorPolicy(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	return RespondSuccess(c, s.processorPolicy())
}

func (s *Server) handleUpdateProcessorPolicy(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	var patch struct {
		Paused     *bool `json:"paused"`
		MarkerJobs *int  `json:"marker_jobs"`
	}
	if c.BodyParser(&patch) != nil {
		return RespondValidationError(c, "Invalid processing options", "")
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	policy := s.processorPolicy()
	if patch.Paused != nil {
		policy.Paused = *patch.Paused
	}
	if patch.MarkerJobs != nil {
		if *patch.MarkerJobs < 1 || *patch.MarkerJobs > taterMediaMarkerMaxWorkers {
			return RespondValidationError(c, "Choose one or two simultaneous marker scans", "")
		}
		policy.MarkerJobs = *patch.MarkerJobs
	}
	if err := writeTaterJSON(s.processorPolicyPath(), policy); err != nil {
		return RespondInternalError(c, "Unable to save processing options", err.Error())
	}
	runtime.policy.Store(&policy)
	if !policy.Paused {
		s.libraryOptimizer.notifyAutomatic()
	}
	return RespondSuccess(c, policy)
}

func (s *Server) processorLinkPath() string {
	return filepath.Join(taterLocalLibraryDataDir(s.configManager.GetConfig()), "processor-link.json")
}

func (s *Server) handleProcessorLink(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	link := processorLink{}
	if err := readProcessorState(s.processorLinkPath(), &link); err != nil {
		return RespondInternalError(c, "Unable to read the server link", err.Error())
	}
	return RespondSuccess(c, fiber.Map{
		"url": link.URL, "has_token": link.Token != "", "pause_during_playback": link.Pause,
		"last_contact": runtime.lastContact, "status": runtime.linkStatus,
		"playback_active": time.Since(runtime.lastContact) < processorReportExpiry && runtime.playback,
	})
}

func (s *Server) handleUpdateProcessorLink(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	var link processorLink
	if err := c.BodyParser(&link); err != nil {
		return RespondValidationError(c, "Invalid server link", err.Error())
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	link.URL = strings.TrimRight(strings.TrimSpace(link.URL), "/")
	link.Token = strings.TrimSpace(link.Token)
	if link.URL != "" {
		address, err := url.Parse(link.URL)
		if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Hostname() == "" ||
			address.User != nil || address.RawQuery != "" || address.Fragment != "" {
			return RespondValidationError(c, "Enter the Server dashboard URL", "Use an HTTP or HTTPS URL without credentials, a query, or a fragment")
		}
		if link.Token == "" {
			var old processorLink
			if err := readProcessorState(s.processorLinkPath(), &old); err != nil {
				return RespondInternalError(c, "Unable to read the server link", err.Error())
			}
			if old.URL == link.URL {
				link.Token = old.Token
			}
		}
		token, err := hex.DecodeString(link.Token)
		if err != nil || len(token) != 32 {
			return RespondValidationError(c, "Enter the pairing token from the Server", "")
		}
	} else {
		link = processorLink{}
	}
	if err := writeTaterJSON(s.processorLinkPath(), link); err != nil {
		return RespondInternalError(c, "Unable to save the server link", err.Error())
	}
	runtime.lastLink, runtime.lastContact, runtime.playback, runtime.linkStatus = link, time.Time{}, false, ""
	return RespondSuccess(c, fiber.Map{"linked": link.URL != ""})
}

// BackgroundPlayback supplies the same local and linked player signal to
// scheduled services outside the API package.
func (s *Server) BackgroundPlayback() background.Playback { return s.processingPlaybackActive }

func (s *Server) processingPlaybackActive() bool {
	if s.streamTracker.hasPlayback() {
		return true
	}
	if s.config == nil || !s.config.Processor {
		return false
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.lastLink.Pause && runtime.playback && time.Since(runtime.lastContact) < processorReportExpiry
}

func (s *Server) processorLifetime(cfg *config.Config) libraryOptimizerLifetimeStats {
	path := libraryOptimizerStatePath(cfg)
	info, err := os.Stat(path)
	if err != nil {
		return libraryOptimizerLifetimeStats{}
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if !info.ModTime().Equal(runtime.lifetimeModified) {
		runtime.lifetime = readLibraryOptimizerStore(cfg).Lifetime
		runtime.lifetimeModified = info.ModTime()
	}
	return runtime.lifetime
}

func (s *Server) processorSnapshot() processorReport {
	cfg := s.configManager.GetConfig()
	opt := s.libraryOptimizer.snapshot()
	markers := s.mediaMarkers.snapshot()
	previews := s.seekPreviews.snapshot()
	index, _ := taterFreshLocalLibraryIndex(cfg)
	optQueued := 0
	if opt.Running {
		optQueued = max(0, opt.Total-opt.Completed-opt.Skipped-opt.Failed)
	}
	previewQueued := 0
	if previews.Running {
		previewQueued = max(0, previews.Total-previews.Checked)
	}
	codecs := map[string]int{}
	var files int
	var libraryBytes int64
	for _, file := range index.Files {
		if strings.EqualFold(file.LibraryType, "music") {
			continue
		}
		files++
		libraryBytes += file.SizeBytes
		codec := normalizeOptimizerCodec(file.VideoCodec)
		if codec == "" {
			codec = "unknown"
		}
		codecs[codec]++
	}
	return processorReport{
		Version: version.Version, Files: files, LibraryBytes: libraryBytes, Codecs: codecs,
		Savings: s.processorLifetime(cfg),
		Jobs: []processorJobSummary{
			{Name: "Library Optimization", State: opt.State, File: opt.CurrentFile, Message: opt.Message,
				Running: opt.Running, Completed: opt.Completed, Queued: optQueued, Failed: opt.Failed,
				Processed: opt.Completed + opt.Skipped + opt.Failed, Total: opt.Total},
			{Name: "Breaks & Credits", State: markers.State, File: markers.CurrentFile, Message: markers.Message,
				Running: markers.Running, Completed: markers.Completed, Queued: markers.Queued, Failed: markers.Failed,
				Processed: markers.Checked, Total: markers.Checked + markers.Queued},
			{Name: "Seek Previews", State: previews.State, File: previews.CurrentFile, Message: previews.Message,
				Running: previews.Running, Completed: previews.Created + previews.Reused, Queued: previewQueued, Failed: previews.Failed,
				Processed: previews.Checked, Total: previews.Total},
		},
	}
}

func (s *Server) handleProcessorOverview(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	return RespondSuccess(c, s.processorSnapshot())
}

func (s *Server) runProcessorReporting(ctx context.Context) {
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	ticker := time.NewTicker(processorReportInterval)
	defer ticker.Stop()
	for {
		s.reportProcessor(ctx, client)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) reportProcessor(ctx context.Context, client *http.Client) {
	var link processorLink
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	err := readProcessorState(s.processorLinkPath(), &link)
	runtime.mu.Unlock()
	if err != nil || link.URL == "" || link.Token == "" {
		return
	}
	report := s.processorSnapshot()
	body, err := json.Marshal(report)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, link.URL+"/api/processing-nodes/report", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+link.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	status := "Playback server unreachable"
	var reply struct {
		Success bool `json:"success"`
		Data    struct {
			Playback bool `json:"playback_active"`
		} `json:"data"`
	}
	if err == nil {
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&reply) == nil && reply.Success {
				status = "Connected"
			}
		case http.StatusUnauthorized:
			status = "Pairing token was rejected"
		default:
			status = "Server did not accept the report"
		}
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.lastLink != (processorLink{}) && runtime.lastLink != link {
		// A link saved while this request was active takes precedence.
		return
	}
	var saved processorLink
	if err := readProcessorState(s.processorLinkPath(), &saved); err != nil || saved != link {
		return
	}
	runtime.lastLink, runtime.linkStatus = link, status
	if status == "Connected" {
		runtime.lastContact, runtime.playback = time.Now().UTC(), reply.Data.Playback
	}
}

func (s *Server) loadProcessingNodes() error {
	runtime := &s.processorWorkspace
	if runtime.nodes != nil {
		return nil
	}
	nodes := map[string]processingNode{}
	if err := readProcessorState(s.processingNodesPath(), &nodes); err != nil {
		return err
	}
	if nodes == nil {
		nodes = map[string]processingNode{}
	}
	runtime.nodes = nodes
	return nil
}

func (s *Server) processingNodesPath() string {
	return filepath.Join(taterLocalLibraryDataDir(s.configManager.GetConfig()), "processing-nodes.json")
}

func (s *Server) saveProcessingNodes() error {
	runtime := &s.processorWorkspace
	if err := writeTaterJSON(s.processingNodesPath(), runtime.nodes); err != nil {
		return err
	}
	runtime.lastNodeSave = time.Now().UTC()
	return nil
}

func (s *Server) handleProcessingNodes(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if err := s.loadProcessingNodes(); err != nil {
		return RespondInternalError(c, "Unable to read the processing nodes", err.Error())
	}
	nodes := make([]processingNode, 0, len(runtime.nodes))
	for _, node := range runtime.nodes {
		node.TokenHash = ""
		node.Online = time.Since(node.LastSeen) < processorReportExpiry
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool { return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name) })
	return RespondSuccess(c, nodes)
}

func (s *Server) handleCreateProcessingNode(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	var request struct {
		Name string `json:"name"`
	}
	if err := c.BodyParser(&request); err != nil {
		return RespondValidationError(c, "Invalid node name", "")
	}
	name := strings.TrimSpace(request.Name)
	if name == "" || len(name) > 80 {
		return RespondValidationError(c, "Enter a node name of up to 80 bytes", "")
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if err := s.loadProcessingNodes(); err != nil {
		return RespondInternalError(c, "Unable to read the processing nodes", err.Error())
	}
	if len(runtime.nodes) >= 32 {
		return RespondConflict(c, "Remove an unused node before adding another", "")
	}
	var key [32]byte
	rand.Read(key[:])
	token := hex.EncodeToString(key[:])
	digest := sha256.Sum256([]byte(token))
	id := hex.EncodeToString(digest[:12])
	node := processingNode{ID: id, Name: name, TokenHash: hex.EncodeToString(digest[:])}
	runtime.nodes[id] = node
	if err := s.saveProcessingNodes(); err != nil {
		delete(runtime.nodes, id)
		return RespondInternalError(c, "Unable to save the processing node", err.Error())
	}
	return RespondSuccess(c, fiber.Map{"id": id, "token": token})
}

func (s *Server) handleRevokeProcessingNode(c *fiber.Ctx) error {
	if !s.workspaceAdmin(c) {
		return nil
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if err := s.loadProcessingNodes(); err != nil {
		return RespondInternalError(c, "Unable to read the processing nodes", err.Error())
	}
	id := c.Params("id")
	node, found := runtime.nodes[id]
	if !found {
		return RespondNotFound(c, "Processing node", "")
	}
	delete(runtime.nodes, id)
	if err := s.saveProcessingNodes(); err != nil {
		runtime.nodes[id] = node
		return RespondInternalError(c, "Unable to revoke the processing node", err.Error())
	}
	return RespondSuccess(c, nil)
}

func (s *Server) handleProcessingNodeReport(c *fiber.Ctx) error {
	token, ok := strings.CutPrefix(c.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 64 {
		return RespondUnauthorized(c, "Processor pairing token required", "")
	}
	runtime := &s.processorWorkspace
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if err := s.loadProcessingNodes(); err != nil {
		slog.Warn("Unable to read the processing nodes", "error", err)
		return RespondServiceUnavailable(c, "Processing nodes are unavailable", "")
	}
	digest := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(digest[:])
	for id, node := range runtime.nodes {
		if subtle.ConstantTimeCompare([]byte(node.TokenHash), []byte(hash)) != 1 {
			continue
		}
		var report processorReport
		if len(c.Body()) > 16*1024 || c.BodyParser(&report) != nil || len(report.Jobs) > 3 {
			return RespondValidationError(c, "Invalid processor status report", "")
		}
		for _, job := range report.Jobs {
			if len(job.Name) > 80 || len(job.State) > 40 || len(job.File) > 512 || len(job.Message) > 512 ||
				job.Completed < 0 || job.Queued < 0 || job.Failed < 0 || job.Processed < 0 || job.Total < 0 {
				return RespondValidationError(c, "Invalid processing job status", "")
			}
		}
		node.processorReport, node.LastSeen = report, time.Now().UTC()
		runtime.nodes[id] = node
		if time.Since(runtime.lastNodeSave) > time.Minute {
			if err := s.saveProcessingNodes(); err != nil {
				slog.Warn("Unable to save processor check-ins", "error", err)
			}
		}
		return RespondSuccess(c, fiber.Map{"playback_active": s.streamTracker.hasPlayback()})
	}
	return RespondUnauthorized(c, "Processor pairing token is invalid", "")
}

func libraryProcessingAllowed(cfg *config.Config, categoryID, task string) bool {
	category, found := taterLocalMediaCategory(cfg, categoryID)
	if !found || category.Processing == nil {
		return true
	}
	switch task {
	case "optimization":
		return category.Processing.Optimization
	case "markers":
		return category.Processing.Markers
	case "seek_previews":
		return category.Processing.SeekPreviews
	default:
		return false
	}
}
