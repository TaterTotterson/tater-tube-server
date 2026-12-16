package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Retro asks separately for art. The regular recommendation feed, launch
// objects, local sidecars and game covers never contain generated images.
const retroArtLimit = 64 << 10

type retroArtState struct {
	sync.Mutex
	profiles map[string]*retroArtProfile
}

type retroArtProfile struct {
	core, model string
	expires     time.Time
	jobs        []*retroArtJob
}

type retroArtJob struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Genre          string `json:"genre,omitempty"`
	Description    string `json:"description,omitempty"`
	key            string
	retry, expires time.Time
}

func retroArtText(s string, limit int) string {
	runes := []rune(cleanTaterText(s))
	return string(runes[:min(limit, len(runes))])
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
		if item.Feedback == "dismissed" || item.Feedback == "not_for_me" {
			continue
		}
		req.Batch = item.BatchID
		req.Watch = append(req.Watch, item.ID)
	}
	for _, game := range games {
		req.Play = append(req.Play, game.ID)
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
	state.Unlock()
	if !enabled {
		return fiber.Map{"enabled": false}
	}

	// Only server-resolved catalog metadata is sent to Core. No player prompts,
	// paths, URLs, viewing history or user-provided artwork enter this queue.
	watch := map[string]*retroArtJob{}
	if len(req.Watch) > 0 && req.Batch != "" && s.queueRepo != nil {
		batch, items, err := s.queueRepo.GetActiveTaterRecommendations(ctx, profile, now)
		if err == nil && batch.ID == req.Batch && batch.CoreID == p.core {
			for _, item := range items {
				if item.Feedback == "dismissed" || item.Feedback == "not_for_me" {
					continue
				}
				var launch taterUsenetItem
				if json.Unmarshal([]byte(item.LaunchJSON), &launch) != nil {
					continue
				}
				watch[item.ID] = &retroArtJob{Kind: item.MediaType, Title: item.Title, Genre: launch.Genre, Description: launch.Description, key: "watch:" + item.CandidateID}
			}
		}
	}
	play := map[string]*retroArtJob{}
	if len(req.Play) > 0 {
		if idx, dir := s.games.Snapshot(); idx != nil && dir == s.gameDir() {
			for _, id := range req.Play {
				if game, ok := idx.GameInfo(id); ok {
					play[id] = &retroArtJob{Kind: "game", Title: game.Title, Genre: game.Genre, Description: game.Description, key: "play:" + game.ID}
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
	p.jobs = slices.DeleteFunc(p.jobs, func(j *retroArtJob) bool { return now.After(j.expires) })
	response := fiber.Map{"enabled": true}
	var priority []*retroArtJob
	queue := func(job *retroArtJob, side string, visible bool) {
		if job == nil || job.Title == "" {
			return
		}
		job.Title = retroArtText(job.Title, 140)
		job.Description = retroArtText(job.Description, 300)
		job.Genre = retroArtText(job.Genre, 64)
		job.key = hashTaterSecret(strings.Join([]string{"pixel-v1", p.model, job.key, job.Title}, "\x00"))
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
			job.expires = now.Add(20 * time.Minute)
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
		Profile string `json:"profile_id"`
		Model   string `json:"model"`
		Ready   bool   `json:"ready"`
		Preload bool   `json:"preload"`
	}
	if c.BodyParser(&req) != nil || len(req.Model) > 160 {
		return RespondValidationError(c, "Invalid art status", "")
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
	defer state.Unlock()
	if state.profiles[profile] != p {
		return RespondSuccess(c, fiber.Map{})
	}
	if req.Ready {
		for _, job := range p.jobs {
			if now.Before(job.retry) || now.After(job.expires) {
				continue
			}
			id, err := randomHex(16)
			if err != nil {
				return RespondInternalError(c, "Unable to assign artwork", "")
			}
			job.ID = id
			job.retry = now.Add(10 * time.Minute)
			return RespondSuccess(c, fiber.Map{"job": job})
		}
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
	}
	if len(c.Body()) > 96<<10 || c.BodyParser(&req) != nil || req.ID == "" {
		return RespondValidationError(c, "Invalid artwork", "")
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
