package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/gofiber/fiber/v2"
)

// Retro asks separately for art. The regular recommendation feed, launch
// objects, local sidecars and game covers never contain generated images.
const retroArtLimit = 64 << 10

// One worker renders a batch serially. At up to nine minutes each, even
// the last of 12 Watch and 6 Play cards must still be claimable.
const retroArtQueueTTL = 4 * time.Hour
const retroArtLease = 10 * time.Minute

type retroArtState struct {
	sync.Mutex
	profiles map[string]*retroArtProfile
}

type retroArtProfile struct {
	core, model string
	expires     time.Time
	jobs        []*retroArtJob
	revision    uint64
}

type retroArtJob struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Genre          string `json:"genre,omitempty"`
	Description    string `json:"description,omitempty"`
	key            string
	retry, expires time.Time
	retired        bool
}

func retroArtText(s string, limit int) string {
	runes := []rune(cleanTaterText(s))
	return string(runes[:min(limit, len(runes))])
}

func newRetroArtJob(model, source, kind, title, genre, description string) *retroArtJob {
	title = retroArtText(title, 140)
	return &retroArtJob{
		Kind: kind, Title: title, Genre: retroArtText(genre, 64), Description: retroArtText(description, 300),
		key: hashTaterSecret(strings.Join([]string{"pixel-v1", model, source, title}, "\x00")),
	}
}

// Only an authoritative refresh can retire work. A player may be showing
// just one card, or a different subset of the games from another device.
func (p *retroArtProfile) refresh(now time.Time, watch, play map[string]*retroArtJob, replaceWatch, replacePlay bool) {
	p.revision++
	current := map[string]bool{}
	for _, job := range watch {
		current[job.key] = true
	}
	for _, job := range play {
		current[job.key] = true
	}
	p.jobs = slices.DeleteFunc(p.jobs, func(j *retroArtJob) bool {
		if current[j.key] {
			j.retired = false
			j.expires = now.Add(retroArtQueueTTL)
			return false
		}
		if (j.Kind == "game" && !replacePlay) || (j.Kind != "game" && !replaceWatch) {
			return false
		}
		if j.ID != "" && now.Before(j.retry) {
			// Keep this claim valid but never assign it again.
			j.retired = true
			j.expires = j.retry
			return false
		}
		return true
	})
}

// A player may still be looking at the previous batch. With no active Core
// list, Retro can still request artwork for its own local suggestions.
func (s *Server) retroPlayFilter(ctx context.Context, profile, owner string, now time.Time) map[string]bool {
	raw, core, err := s.queueRepo.ActiveTaterGamePicks(ctx, profile, now)
	if err == sql.ErrNoRows {
		return nil
	}
	allowed := map[string]bool{}
	var picks []gamePick
	if err == nil && core == owner && json.Unmarshal([]byte(raw), &picks) == nil {
		for _, g := range picks {
			allowed[g.ID] = true
		}
	}
	return allowed
}

func (s *Server) retroArtDir() string {
	return filepath.Join(taterLocalLibraryDataDir(s.configManager.GetConfig()), "retro-pick-art")
}

type retroArtRequest struct {
	Profile string   `json:"profile_id"`
	Batch   string   `json:"batch_id"`
	Watch   []string `json:"watch_ids"`
	Play    []string `json:"game_ids"`
	Warm    bool     `json:"warm"`
}

// Schedule the published batch without requiring a Retro player to be online.
func (s *Server) warmRetroBatch(ctx context.Context, profile, core string, items []database.TaterRecommendation, games []gamePick) {
	req := retroArtRequest{Profile: profile, Warm: true}
	for _, item := range items {
		req.Batch = item.BatchID
		if item.Feedback == "dismissed" || item.Feedback == "not_for_me" {
			continue
		}
		req.Watch = append(req.Watch, item.ID)
	}
	if games != nil {
		req.Play = make([]string, len(games))
		for i, game := range games {
			req.Play[i] = game.ID
		}
	}
	s.retroArtwork(ctx, req, core)
}

func (s *Server) handleRetroPickArt(c *fiber.Ctx) error {
	if _, _, ok := s.taterAuthorizedConfig(c); !ok {
		return nil
	}
	var req retroArtRequest
	if len(c.Body()) > 8192 || c.BodyParser(&req) != nil || len(req.Watch) > 12 || len(req.Play) > 3 {
		return RespondValidationError(c, "Invalid pick list", "")
	}
	c.Set("Cache-Control", "no-store")
	return RespondSuccess(c, s.retroArtwork(c.Context(), req, ""))
}

func (s *Server) retroArtwork(ctx context.Context, req retroArtRequest, owner string) fiber.Map {
	now := time.Now().UTC()
	profile := cleanTaterProfileID(req.Profile)
	state := &s.retroArt
	state.Lock()
	p := state.profiles[profile]
	enabled := p != nil && now.Before(p.expires) && (owner == "" || owner == p.core)
	if !enabled {
		state.Unlock()
		return fiber.Map{"enabled": false}
	}
	revision := p.revision
	state.Unlock()

	// Only server-resolved catalog metadata is sent to Core. No player prompts,
	// paths, URLs, viewing history or user-provided artwork enter this queue.
	watch := map[string]*retroArtJob{}
	currentBatch := false
	if (len(req.Watch) > 0 || owner != "") && req.Batch != "" && s.queueRepo != nil {
		batch, items, err := s.queueRepo.GetActiveTaterRecommendations(ctx, profile, now)
		if err == nil && batch.ID == req.Batch && batch.CoreID == p.core {
			currentBatch = true
			for _, item := range items {
				if item.Feedback == "dismissed" || item.Feedback == "not_for_me" {
					continue
				}
				var launch taterUsenetItem
				if json.Unmarshal([]byte(item.LaunchJSON), &launch) != nil {
					continue
				}
				watch[item.ID] = newRetroArtJob(p.model, "watch:"+item.CandidateID, item.MediaType, item.Title, launch.Genre, launch.Description)
			}
		}
	}
	var allowed map[string]bool
	if owner == "" && len(req.Play) > 0 && s.queueRepo != nil {
		allowed = s.retroPlayFilter(ctx, profile, p.core, now)
	}
	play := map[string]*retroArtJob{}
	if len(req.Play) > 0 {
		if idx, dir := s.games.Snapshot(); idx != nil && dir == s.gameDir() {
			for _, id := range req.Play {
				if allowed != nil && !allowed[id] {
					continue
				}
				if game, ok := idx.GameInfo(id); ok {
					play[id] = newRetroArtJob(p.model, "play:"+game.ID, "game", game.Title, game.Genre, game.Description)
				}
			}
		}
	}
	dir := s.retroArtDir()
	state.Lock()
	defer state.Unlock()
	if p != state.profiles[profile] {
		return fiber.Map{"enabled": false}
	}
	if revision != p.revision && owner == "" {
		// A refresh completed while resolving the player's catalog IDs.
		return fiber.Map{"enabled": true, "pending": true}
	}
	p.jobs = slices.DeleteFunc(p.jobs, func(j *retroArtJob) bool { return now.After(j.expires) })
	if req.Warm && owner != "" {
		p.refresh(now, watch, play, currentBatch, req.Play != nil)
	}
	response := fiber.Map{"enabled": true}
	var priority []*retroArtJob
	queue := func(job *retroArtJob, side string, visible bool) {
		if job == nil || job.Title == "" {
			return
		}
		file := filepath.Join(dir, job.key+".png")
		if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= retroArtLimit {
			if visible && !req.Warm {
				if data, err := os.ReadFile(file); err == nil {
					response[side] = base64.StdEncoding.EncodeToString(data)
				}
			}
			return
		}
		pos := slices.IndexFunc(p.jobs, func(next *retroArtJob) bool { return next.key == job.key })
		if pos >= 0 {
			job = p.jobs[pos]
		} else if len(p.jobs) < 32 {
			job.expires = now.Add(retroArtQueueTTL)
			p.jobs = append(p.jobs, job)
		} else {
			return
		}
		if visible {
			response["pending"] = true
			priority = append(priority, job)
		}
	}
	for i := 0; i < max(len(req.Watch), len(req.Play)); i++ {
		if i < len(req.Watch) {
			queue(watch[req.Watch[i]], "watch", i == 0)
		}
		if i < len(req.Play) {
			queue(play[req.Play[i]], "play", i == 0)
		}
	}
	// Visible cards take priority over queued suggestions, including on scroll.
	p.jobs = slices.DeleteFunc(p.jobs, func(j *retroArtJob) bool { return slices.Contains(priority, j) })
	p.jobs = append(priority, p.jobs...)
	return response
}

func (s *Server) handleRetroArtClaim(c *fiber.Ctx) error {
	core, ok := s.taterCoreAuthorized(c)
	if !ok {
		return nil
	}
	var req struct {
		Profile    string `json:"profile_id"`
		Model      string `json:"model"`
		Ready      bool   `json:"ready"`
		Preload    bool   `json:"preload"`
		Covers     bool   `json:"covers"`
		CoverReady bool   `json:"cover_ready"`
		Edit       bool   `json:"edit"`
		CoverID    string `json:"cover_id"`
	}
	if c.BodyParser(&req) != nil || len(req.Model) > 160 {
		return RespondValidationError(c, "Invalid art status", "")
	}
	if req.Covers {
		s.pixelArt.heartbeat(core.ID, req.Model != "", req.Edit)
	}
	profile := cleanTaterProfileID(req.Profile)
	state := &s.retroArt
	state.Lock()
	now := time.Now().UTC()
	if state.profiles == nil {
		state.profiles = map[string]*retroArtProfile{}
	}
	for id, p := range state.profiles {
		if now.After(p.expires) || (p.core == core.ID && (id != profile || p.model != req.Model)) {
			delete(state.profiles, id)
		}
	}
	if req.Model == "" {
		state.Unlock()
		return RespondSuccess(c, fiber.Map{})
	}
	p := state.profiles[profile]
	preload := p == nil && req.Preload
	if p == nil {
		p = &retroArtProfile{core: core.ID, model: req.Model}
		state.profiles[profile] = p
	}
	if p.core != core.ID {
		state.Unlock()
		return RespondSuccess(c, fiber.Map{})
	}
	p.expires = now.Add(90 * time.Second)
	if preload {
		// Also backfill on startup or when the image model is enabled later.
		state.Unlock()
		b, items, err := s.queueRepo.GetActiveTaterRecommendations(c.Context(), profile, now)
		if err != nil || b.CoreID != core.ID {
			items = nil
		}
		games, owner := s.activeGamePicks(c.Context(), profile)
		if owner != core.ID {
			games = nil
		}
		s.warmRetroBatch(c.Context(), profile, core.ID, items, games)
		state.Lock()
	}
	if state.profiles[profile] != p {
		state.Unlock()
		return RespondSuccess(c, fiber.Map{})
	}
	if req.Ready {
		for _, job := range p.jobs {
			if job.retired || now.Before(job.retry) || now.After(job.expires) {
				continue
			}
			id, err := randomHex(16)
			if err != nil {
				state.Unlock()
				return RespondInternalError(c, "Unable to assign artwork", "")
			}
			job.ID = id
			job.retry = now.Add(retroArtLease)
			// A job claimed near the queue deadline still has a full render window.
			if job.expires.Before(job.retry) {
				job.expires = job.retry
			}
			defer state.Unlock()
			return RespondSuccess(c, fiber.Map{"job": job})
		}
	}
	state.Unlock()
	if req.Covers && (req.CoverReady || req.CoverID != "") {
		return s.claimPixelCover(c, core.ID, req.CoverID, req.Edit)
	}
	return RespondSuccess(c, fiber.Map{})
}

func (s *Server) handleRetroArtComplete(c *fiber.Ctx) error {
	core, ok := s.taterCoreAuthorized(c)
	if !ok {
		return nil
	}
	var req struct {
		Profile string `json:"profile_id"`
		ID      string `json:"id"`
		PNG     string `json:"png"`
		Cover   bool   `json:"cover"`
	}
	if len(c.Body()) > 256<<10 || c.BodyParser(&req) != nil || req.ID == "" || (!req.Cover && len(c.Body()) > 96<<10) {
		return RespondValidationError(c, "Invalid artwork", "")
	}
	if req.Cover {
		return s.completePixelCover(c, core.ID, req.ID, req.PNG)
	}
	var data []byte
	if req.PNG != "" {
		b, err := base64.StdEncoding.DecodeString(req.PNG)
		if err != nil || len(b) > retroArtLimit {
			return RespondValidationError(c, "Invalid artwork", "")
		}
		config, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || config.Width != 240 || config.Height != 124 {
			return RespondValidationError(c, "Expected a 240 by 124 PNG", "")
		}
		if _, err := png.Decode(bytes.NewReader(b)); err != nil {
			return RespondValidationError(c, "Invalid PNG", "")
		}
		data = b
	}
	state := &s.retroArt
	state.Lock()
	defer state.Unlock()
	p := state.profiles[cleanTaterProfileID(req.Profile)]
	now := time.Now().UTC()
	if p != nil && p.core == core.ID && now.Before(p.expires) {
		for i, job := range p.jobs {
			if job.ID != req.ID || now.After(job.retry) || now.After(job.expires) {
				continue
			}
			job.ID = ""
			job.retry = now.Add(2 * time.Minute)
			if len(data) > 0 {
				if err := saveRetroArt(s.retroArtDir(), job.key, data); err != nil {
					return RespondInternalError(c, "Could not save pick art", "")
				}
			}
			if len(data) > 0 || job.retired {
				p.jobs = slices.Delete(p.jobs, i, i+1)
			}
			return RespondSuccess(c, fiber.Map{})
		}
	}
	return RespondNotFound(c, "Artwork request", req.ID)
}

// At most 512 small thumbnails (32 MiB), independent of the user's ROM/media folders.
func saveRetroArt(dir, key string, data []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".card-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, key+".png")); err != nil {
		return err
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) > 512 {
		var cards []os.FileInfo
		for _, entry := range entries {
			if len(entry.Name()) == 68 && strings.HasSuffix(entry.Name(), ".png") && strings.Trim(strings.TrimSuffix(entry.Name(), ".png"), "0123456789abcdef") == "" {
				if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
					cards = append(cards, info)
				}
			}
		}
		slices.SortFunc(cards, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
		for _, old := range cards[:max(0, len(cards)-512)] {
			_ = os.Remove(filepath.Join(dir, old.Name()))
		}
	}
	return nil
}
