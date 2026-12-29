package api

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/database"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
	"github.com/gofiber/fiber/v2"
)

type taterPlayState struct {
	ID          string `json:"id"`
	SeriesID    string `json:"seriesId,omitempty"`
	Title       string `json:"title"`
	SeriesTitle string `json:"seriesTitle,omitempty"`
	MediaType   string `json:"mediaType,omitempty"`
	Category    string `json:"category,omitempty"`
	CategoryID  string `json:"categoryId,omitempty"`
	SourceIndex int    `json:"sourceIndex,omitempty"`
	Path        string `json:"path,omitempty"`
	NzbURL      string `json:"nzbUrl,omitempty"`
	StreamIndex int    `json:"discoverStreamIndex,omitempty"`
	SourceTitle string `json:"discoverSourceTitle,omitempty"`
	Poster      string `json:"poster,omitempty"`
	Backdrop    string `json:"backdrop,omitempty"`
	Description string `json:"description,omitempty"`
	Date        string `json:"date,omitempty"`
	PositionMS  int64  `json:"positionMs,omitempty"`
	DurationMS  int64  `json:"durationMs,omitempty"`
	Completed   bool   `json:"completed,omitempty"`
	// These fields describe the current playback report. Clear them before
	// persisting the resume state; viewing events have their own history.
	PlaybackActive *bool     `json:"playbackActive,omitempty"`
	ViewingEventID string    `json:"viewingEventId,omitempty"`
	WatchedMS      int64     `json:"watchedMs,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type taterPlayStateStore struct {
	Items map[string]taterPlayState `json:"items"`
}

var taterPlayStateMu sync.Mutex

func (s *Server) handleTaterPlayStateContinue(c *fiber.Ctx) error {
	cfg, playerToken, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	baseURL := resolveBaseURL(c, "")
	lightweight := c.QueryBool("xbox_browse", false)
	if lightweight {
		baseURL, playerToken = "", ""
	}
	rows, err := taterBrowseContinueWatchingItems(cfg, baseURL, playerToken, !lightweight, 0)
	if err != nil {
		return RespondServiceUnavailable(c, "Failed to load play state", err.Error())
	}
	if lightweight {
		return RespondSuccess(c, fiber.Map{"items": xboxMediaBrowseRows(cfg, rows)})
	}
	decorateTaterPlayerHomeItems(cfg, baseURL, playerToken, rows)
	return RespondSuccess(c, fiber.Map{"items": rows})
}

func taterContinueWatchingItems(cfg *config.Config, baseURL, playerToken string) ([]taterUsenetItem, error) {
	return taterBrowseContinueWatchingItems(cfg, baseURL, playerToken, true, 0)
}

func taterBrowseContinueWatchingItems(cfg *config.Config, baseURL, playerToken string, withLiveMetadata bool, limit int) ([]taterUsenetItem, error) {
	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		return nil, err
	}
	return taterContinueWatchingRows(cfg, store, baseURL, playerToken, withLiveMetadata, limit), nil
}

func taterContinueWatchingRows(cfg *config.Config, store taterPlayStateStore, baseURL, playerToken string, withLiveMetadata bool, limit int) []taterUsenetItem {
	states := make([]taterPlayState, 0, len(store.Items))
	for _, state := range store.Items {
		states = append(states, state)
	}
	sort.SliceStable(states, func(i, j int) bool {
		return states[i].UpdatedAt.After(states[j].UpdatedAt)
	})

	rows := make([]taterUsenetItem, 0, len(states))
	seen := make(map[string]struct{})
	// Home only needs a handful of rows. Resolve next episodes in playback
	// order so old series don't trigger lookups before recent items can appear.
	for _, state := range states {
		displayState, ok := taterContinueDisplayState(cfg, state)
		if !ok {
			continue
		}
		key := displayState.ID
		if strings.TrimSpace(displayState.SeriesID) != "" {
			key = displayState.SeriesID
		}
		if _, exists := seen[key]; exists {
			continue
		}
		row := taterPlayStateToItem(displayState, baseURL, playerToken)
		if row.PlayStateID == "" {
			continue
		}
		seen[key] = struct{}{}
		if withLiveMetadata {
			taterApplyPlayStateMetadata(cfg, &row)
		}
		row.Index = len(rows) + 1
		rows = append(rows, row)
		if len(rows) == limit {
			break
		}
	}

	return rows
}

func (s *Server) handleTaterPlayStateSave(c *fiber.Ctx) error {
	cfg, playerToken, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}

	var req taterPlayState
	if err := c.BodyParser(&req); err != nil {
		return RespondValidationError(c, "Invalid play state", err.Error())
	}
	viewingEventID := strings.TrimSpace(req.ViewingEventID)
	if viewingEventID != "" && (!gamePlaybackSessionID.MatchString(viewingEventID) ||
		req.WatchedMS < 0 || req.WatchedMS > int64(maxGamePlaybackTime/time.Millisecond)) {
		return RespondValidationError(c, "Invalid viewing event", "")
	}
	viewedMS := req.WatchedMS
	req.ViewingEventID, req.WatchedMS = "", 0

	req.NzbURL = taterStripNewznabAuth(req.NzbURL)
	req.MediaType = strings.TrimSpace(req.MediaType)
	req.Title = cleanTaterText(req.Title)
	req.SeriesTitle = cleanTaterText(req.SeriesTitle)
	req.Category = cleanTaterText(req.Category)
	req.Description = cleanTaterText(req.Description)
	req.Date = cleanTaterText(req.Date)
	req.SourceTitle = cleanTaterText(req.SourceTitle)
	req.Poster = strings.TrimSpace(req.Poster)
	req.Backdrop = strings.TrimSpace(req.Backdrop)
	req.ID = strings.TrimSpace(req.ID)
	if req.NzbURL != "" {
		req.CategoryID = "discover"
		req.Path = ""
		req.SeriesID = ""
		if req.ID == "" {
			req.ID = taterNzbWatchAgainID(req.Title, req.NzbURL)
		}
		if req.ID == "" {
			return RespondValidationError(c, "Invalid play state", "Discover playStateId is required")
		}
	} else {
		req.CategoryID = "local:" + taterRawLocalCategoryID(req.CategoryID)
		req.Path = cleanLocalRelativePath(req.Path)
		if req.ID == "" {
			req.ID = taterLocalPlayStateID(req.CategoryID, req.SourceIndex, req.Path)
		}
		if req.ID == "" || req.Path == "" {
			return RespondValidationError(c, "Invalid play state", "playStateId or local path is required")
		}
		if req.SeriesID == "" && strings.EqualFold(req.MediaType, "episode") {
			req.SeriesID = taterLocalSeriesStateID(req.CategoryID, req.SourceIndex, req.Path)
		}
		if req.SeriesTitle == "" && strings.EqualFold(req.MediaType, "episode") {
			req.SeriesTitle = taterSeriesTitleFromPath(req.Path)
		}
		if strings.EqualFold(req.MediaType, "episode") && req.SeriesID != "" {
			req.ID = req.SeriesID
		}
	}
	if req.PositionMS < 0 {
		req.PositionMS = 0
	}
	if req.DurationMS < 0 {
		req.DurationMS = 0
	}
	if req.Title == "" && req.Path != "" {
		req.Title = cleanMovieTitleFromName(strings.TrimSuffix(filepath.Base(req.Path), filepath.Ext(req.Path)))
	}
	req.UpdatedAt = time.Now().UTC()
	explicitlyCompleted := req.Completed
	if taterPlayStateCompleted(req) {
		req.Completed = true
	}
	playbackActive := req.PlaybackActive
	req.PlaybackActive = nil

	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		return RespondServiceUnavailable(c, "Failed to load play state", err.Error())
	}
	store.Items[req.ID] = req
	if err := saveTaterPlayStateStore(cfg, store); err != nil {
		return RespondServiceUnavailable(c, "Failed to save play state", err.Error())
	}
	if viewingEventID != "" && s.queueRepo != nil {
		if player, found := findTaterPlayerByToken(cfg, playerToken); found {
			metadata := "{}"
			if viewedMS > 0 {
				metadata = fmt.Sprintf(`{"watched_ms":%d}`, viewedMS)
			}
			source := "local"
			if req.NzbURL != "" {
				source = "stream"
			}
			state := "stopped"
			if req.Completed {
				state = "completed"
			}
			now := time.Now().UTC()
			if err := s.queueRepo.UpsertTaterViewingEvent(c.Context(), database.TaterViewingEvent{
				EventID: viewingEventID, ProfileID: taterDefaultProfileID, PlayerID: player.ID,
				Source: source, MediaID: req.ID, MediaType: req.MediaType, Title: req.Title,
				SeriesTitle: req.SeriesTitle, PositionMS: req.PositionMS, DurationMS: req.DurationMS,
				State: state, OccurredAt: now, MetadataJSON: metadata, CreatedAt: now,
			}); err != nil {
				return RespondInternalError(c, "Failed to save viewing history", err.Error())
			}
		}
	}

	if playbackActive != nil {
		if player, found := findTaterPlayerByToken(cfg, playerToken); found {
			if s.streamTracker != nil {
				filePath := req.Path
				source := "Local"
				if req.NzbURL != "" {
					filePath = req.SourceTitle
					source = "Discovery"
				}
				if strings.TrimSpace(filePath) == "" {
					filePath = req.Title
				}
				s.streamTracker.SetPlayerPlaybackPresence(nzbfilesystem.ActiveStream{
					FilePath:         filePath,
					Source:           source,
					PlayerID:         player.ID,
					UserName:         taterPlayerDisplayName(player),
					MediaID:          req.ID,
					MediaTitle:       req.Title,
					MediaType:        req.MediaType,
					SeriesTitle:      req.SeriesTitle,
					CategoryID:       req.CategoryID,
					SourceIndex:      req.SourceIndex,
					MediaPath:        req.Path,
					Poster:           req.Poster,
					Backdrop:         req.Backdrop,
					ClientIP:         c.IP(),
					UserAgent:        c.Get("User-Agent"),
					PlaybackPosition: float64(req.PositionMS) / 1000,
					MediaDuration:    float64(req.DurationMS) / 1000,
				}, *playbackActive && !explicitlyCompleted)
			}
			if !*playbackActive || explicitlyCompleted {
				stopTaterPlaybackForPlayer(player.ID, taterPlayerDisplayName(player), s.streamTracker)
			}
			s.wakeTaterDisplay(player.ID)
		}
	}

	return RespondSuccess(c, fiber.Map{"saved": true})
}

func (s *Server) handleTaterPlayStateClear(c *fiber.Ctx) error {
	cfg, _, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}

	var req taterPlayState
	if err := c.BodyParser(&req); err != nil {
		return RespondValidationError(c, "Invalid play state", err.Error())
	}

	req.CategoryID = "local:" + taterRawLocalCategoryID(req.CategoryID)
	req.Path = cleanLocalRelativePath(req.Path)
	req.MediaType = strings.TrimSpace(req.MediaType)
	req.ID = strings.TrimSpace(req.ID)
	req.SeriesID = strings.TrimSpace(req.SeriesID)
	if req.ID == "" && req.Path != "" {
		req.ID = taterLocalPlayStateID(req.CategoryID, req.SourceIndex, req.Path)
	}
	if req.SeriesID == "" && strings.EqualFold(req.MediaType, "episode") && req.Path != "" {
		req.SeriesID = taterLocalSeriesStateID(req.CategoryID, req.SourceIndex, req.Path)
	}

	ids := map[string]bool{}
	for _, id := range []string{req.ID, req.SeriesID} {
		if id = strings.TrimSpace(id); id != "" {
			ids[id] = true
		}
	}
	if req.Path != "" {
		if id := taterLocalPlayStateID(req.CategoryID, req.SourceIndex, req.Path); id != "" {
			ids[id] = true
		}
		if strings.EqualFold(req.MediaType, "episode") {
			if id := taterLocalSeriesStateID(req.CategoryID, req.SourceIndex, req.Path); id != "" {
				ids[id] = true
			}
		}
	}
	if len(ids) == 0 {
		return RespondValidationError(c, "Invalid play state", "playStateId or local path is required")
	}

	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		return RespondServiceUnavailable(c, "Failed to load play state", err.Error())
	}
	cleared := false
	for id := range ids {
		if _, exists := store.Items[id]; exists {
			delete(store.Items, id)
			cleared = true
		}
	}
	if cleared {
		if err := saveTaterPlayStateStore(cfg, store); err != nil {
			return RespondServiceUnavailable(c, "Failed to clear play state", err.Error())
		}
	}

	return RespondSuccess(c, fiber.Map{"cleared": true})
}

func (s *Server) handleTaterPlayStateNext(c *fiber.Ctx) error {
	cfg, playerToken, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}

	var current taterPlayState
	if err := c.BodyParser(&current); err != nil {
		return RespondValidationError(c, "Invalid current episode", err.Error())
	}
	current.CategoryID = "local:" + taterRawLocalCategoryID(current.CategoryID)
	current.Path = cleanLocalRelativePath(current.Path)
	current.MediaType = strings.TrimSpace(current.MediaType)
	current.SeriesTitle = cleanTaterText(current.SeriesTitle)
	if !strings.EqualFold(current.MediaType, "episode") || current.Path == "" {
		return RespondSuccess(c, fiber.Map{"item": nil})
	}

	next, found := taterNextEpisodePlayState(cfg, current)
	if !found {
		return RespondSuccess(c, fiber.Map{"item": nil})
	}
	return RespondSuccess(c, fiber.Map{
		"item": taterPlayStateToItem(next, resolveBaseURL(c, ""), playerToken),
	})
}

func taterAttachLocalPlayStates(cfg *config.Config, items []taterUsenetItem) []taterUsenetItem {
	if len(items) == 0 {
		return items
	}
	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		store = taterPlayStateStore{Items: map[string]taterPlayState{}}
	}
	taterApplyLocalPlayStates(store, items)
	return items
}

func taterApplyLocalPlayStates(store taterPlayStateStore, items []taterUsenetItem) {
	for i := range items {
		if items[i].Type != "localFile" {
			continue
		}
		taterSetLocalPlayStateIDs(&items[i])
		state, ok := store.Items[items[i].PlayStateID]
		if !ok && items[i].SeriesStateID != "" {
			state, ok = store.Items[items[i].SeriesStateID]
			if ok && cleanLocalRelativePath(state.Path) != cleanLocalRelativePath(items[i].Path) {
				ok = false
			}
		}
		if !ok || !taterShouldContinue(state) {
			continue
		}
		taterApplyPlayStateToItem(&items[i], state)
	}
}

func taterAttachLocalFolderProgress(cfg *config.Config, baseURL, playerToken string, items []taterUsenetItem) []taterUsenetItem {
	if len(items) == 0 {
		return items
	}
	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		return items
	}
	for i := range items {
		item := &items[i]
		if item.Type != "localFolder" ||
			(!strings.EqualFold(item.MediaType, "show") && !strings.EqualFold(item.MediaType, "season")) {
			continue
		}
		seriesID := taterLocalSeriesStateID(item.CategoryID, item.SourceIndex, item.Path)
		state, ok := store.Items[seriesID]
		if !ok {
			continue
		}
		displayState, ok := taterContinueDisplayState(cfg, state)
		if !ok || taterSeriesKeyFromPath(displayState.Path) != taterSeriesKeyFromPath(item.Path) {
			continue
		}
		if strings.EqualFold(item.MediaType, "season") {
			seasonPrefix := cleanLocalRelativePath(item.Path) + "/"
			if !strings.HasPrefix(cleanLocalRelativePath(displayState.Path), seasonPrefix) {
				continue
			}
		}

		resume := taterPlayStateToItem(displayState, baseURL, playerToken)
		resumeRows := []taterUsenetItem{resume}
		decorateTaterPlayerHomeItems(cfg, baseURL, playerToken, resumeRows)
		resume = resumeRows[0]
		if strings.TrimSpace(resume.Poster) == "" {
			resume.Poster = item.Poster
			resume.HasArtwork = resume.Poster != ""
		}
		item.SeriesStateID = seriesID
		item.ResumeTitle = resume.Title
		item.ResumeItem = &resume
		item.ViewOffset = resume.ViewOffset
		item.ViewOffsetSec = resume.ViewOffsetSec
		item.ProgressPercent = resume.ProgressPercent
		item.Duration = resume.Duration
		item.DurationSeconds = resume.DurationSeconds
		item.DurationDisplay = resume.DurationDisplay
		item.VideoWidth = resume.VideoWidth
		item.VideoHeight = resume.VideoHeight
		item.VideoCodec = resume.VideoCodec
		item.VideoProfile = resume.VideoProfile
		item.VideoRange = resume.VideoRange
		item.AudioCodec = resume.AudioCodec
		item.AudioProfile = resume.AudioProfile
		item.AudioChannels = resume.AudioChannels
		item.AudioLayout = resume.AudioLayout
	}
	return items
}

func taterSetLocalPlayStateIDs(item *taterUsenetItem) {
	if item == nil {
		return
	}
	item.CategoryID = "local:" + taterRawLocalCategoryID(item.CategoryID)
	item.PlayStateID = taterLocalPlayStateID(item.CategoryID, item.SourceIndex, item.Path)
	if strings.EqualFold(item.MediaType, "episode") {
		item.SeriesStateID = taterLocalSeriesStateID(item.CategoryID, item.SourceIndex, item.Path)
	}
}

func taterApplyPlayStateToItem(item *taterUsenetItem, state taterPlayState) {
	if item == nil {
		return
	}
	item.ViewOffset = state.PositionMS
	item.ViewOffsetSec = float64(state.PositionMS) / 1000.0
	if state.DurationMS > 0 && item.DurationSeconds <= 0 {
		attachTaterDuration(item, float64(state.DurationMS)/1000.0)
	}
	if state.DurationMS > 0 {
		item.ProgressPercent = math.Round((float64(state.PositionMS)/float64(state.DurationMS))*1000) / 10
	}
}

func taterPlayStateToItem(state taterPlayState, baseURL, playerToken string) taterUsenetItem {
	if strings.TrimSpace(state.NzbURL) != "" {
		row := taterUsenetItem{
			Title:         state.Title,
			Key:           state.ID,
			RatingKey:     state.ID,
			NzbURL:        state.NzbURL,
			Type:          "watchAgain",
			MediaType:     state.MediaType,
			Category:      state.Category,
			CategoryID:    "discover",
			DiscoverIndex: state.StreamIndex,
			DiscoverTitle: state.SourceTitle,
			PlayStateID:   state.ID,
			ViewOffset:    state.PositionMS,
			ViewOffsetSec: float64(state.PositionMS) / 1000.0,
			Poster:        state.Poster,
			Backdrop:      state.Backdrop,
			Description:   state.Description,
			Date:          state.Date,
			SeekMode:      "client",
			SizeText:      "RESUME",
		}
		if state.DurationMS > 0 {
			attachTaterDuration(&row, float64(state.DurationMS)/1000.0)
		}
		taterApplyPlayStateToItem(&row, state)
		return row
	}

	categoryID := "local:" + taterRawLocalCategoryID(state.CategoryID)
	row := taterUsenetItem{
		Title:         state.Title,
		Key:           state.ID,
		RatingKey:     state.ID,
		Type:          "localFile",
		MediaType:     state.MediaType,
		CategoryID:    categoryID,
		SourceIndex:   state.SourceIndex,
		Path:          state.Path,
		StreamURL:     taterLocalStreamURL(baseURL, taterRawLocalCategoryID(categoryID), state.SourceIndex, state.Path, playerToken),
		SeekMode:      "client",
		PlayStateID:   state.ID,
		SeriesStateID: state.SeriesID,
		ViewOffset:    state.PositionMS,
		ViewOffsetSec: float64(state.PositionMS) / 1000.0,
	}
	if row.Title == "" {
		row.Title = cleanMovieTitleFromName(strings.TrimSuffix(filepath.Base(row.Path), filepath.Ext(row.Path)))
	}
	if state.DurationMS > 0 {
		attachTaterDuration(&row, float64(state.DurationMS)/1000.0)
	}
	if state.SeriesTitle != "" {
		row.SizeText = state.SeriesTitle
	} else if row.DurationDisplay != "" {
		row.SizeText = "RESUME " + row.DurationDisplay
	} else {
		row.SizeText = "RESUME"
	}
	taterApplyPlayStateToItem(&row, state)
	return row
}

func taterApplyPlayStateMetadata(cfg *config.Config, item *taterUsenetItem) {
	if cfg == nil || item == nil || strings.TrimSpace(item.Path) == "" {
		return
	}
	category, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(item.CategoryID))
	if !ok {
		return
	}
	roots := taterLocalMediaCategoryPaths(category)
	if item.SourceIndex < 0 || item.SourceIndex >= len(roots) {
		return
	}
	mediaPath := filepath.Join(roots[item.SourceIndex], filepath.FromSlash(item.Path))
	taterApplyLocalMetadata(mediaPath, item)
}

func taterContinueDisplayState(cfg *config.Config, state taterPlayState) (taterPlayState, bool) {
	if strings.EqualFold(state.MediaType, "episode") {
		if state.Completed || taterPlayStateCompleted(state) {
			return taterNextEpisodePlayState(cfg, state)
		}
		if !taterShouldContinue(state) {
			return taterPlayState{}, false
		}
		return state, true
	}
	if !taterShouldContinue(state) {
		return taterPlayState{}, false
	}
	return state, true
}

func taterShouldContinue(state taterPlayState) bool {
	if state.Completed || strings.TrimSpace(state.ID) == "" {
		return false
	}
	if strings.TrimSpace(state.Path) == "" && strings.TrimSpace(state.NzbURL) == "" {
		return false
	}
	return !taterPlayStateCompleted(state)
}

func taterPlayStateCompleted(state taterPlayState) bool {
	if state.Completed {
		return true
	}
	if state.DurationMS <= 0 {
		return false
	}
	remaining := state.DurationMS - state.PositionMS
	threshold := state.DurationMS / 20
	if state.DurationMS < 300_000 {
		threshold = 10_000
	} else {
		threshold = max(int64(30_000), min(int64(300_000), threshold))
	}
	return remaining <= threshold
}

func taterPlayStateStorePath(cfg *config.Config) string {
	dir := "."
	if cfg != nil {
		if strings.TrimSpace(cfg.Database.Path) != "" {
			dir = filepath.Dir(cfg.Database.Path)
		} else if strings.TrimSpace(cfg.Metadata.RootPath) != "" {
			dir = filepath.Dir(cfg.Metadata.RootPath)
		}
	}
	return filepath.Join(dir, "tater-play-state.json")
}

func taterNextEpisodePlayState(cfg *config.Config, state taterPlayState) (taterPlayState, bool) {
	if cfg == nil {
		return taterPlayState{}, false
	}
	cat, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(state.CategoryID))
	if !ok || !strings.EqualFold(strings.TrimSpace(cat.LibraryType), "tv") {
		return taterPlayState{}, false
	}
	paths := taterLocalMediaCategoryPaths(cat)
	if state.SourceIndex < 0 || state.SourceIndex >= len(paths) {
		return taterPlayState{}, false
	}
	showPath := taterSeriesKeyFromPath(state.Path)
	if showPath == "" {
		return taterPlayState{}, false
	}
	episodes, err := taterLocalSeriesEpisodeItems(cfg, cat, paths[state.SourceIndex], state.SourceIndex, showPath, "", "", false)
	if err != nil || len(episodes) == 0 {
		return taterPlayState{}, false
	}

	currentPath := cleanLocalRelativePath(state.Path)
	for i, item := range episodes {
		if cleanLocalRelativePath(item.Path) != currentPath {
			continue
		}
		if i+1 >= len(episodes) {
			return taterPlayState{}, false
		}
		next := episodes[i+1]
		seriesID := state.SeriesID
		if seriesID == "" {
			seriesID = taterLocalSeriesStateID(next.CategoryID, next.SourceIndex, next.Path)
		}
		seriesTitle := state.SeriesTitle
		if seriesTitle == "" {
			seriesTitle = taterSeriesTitleFromPath(next.Path)
		}
		return taterPlayState{
			ID:          seriesID,
			SeriesID:    seriesID,
			Title:       next.Title,
			SeriesTitle: seriesTitle,
			MediaType:   "episode",
			CategoryID:  next.CategoryID,
			SourceIndex: next.SourceIndex,
			Path:        next.Path,
			PositionMS:  0,
			DurationMS:  int64(math.Round(next.DurationSeconds * 1000)),
			Completed:   false,
			UpdatedAt:   state.UpdatedAt,
		}, true
	}
	return taterPlayState{}, false
}

func taterLocalSeriesEpisodeItems(cfg *config.Config, cat config.LocalMediaCategory, root string, sourceIndex int, showPath, baseURL, playerToken string, withMarkers bool) ([]taterUsenetItem, error) {
	showPath = cleanLocalRelativePath(showPath)
	if showPath == "" {
		return nil, fmt.Errorf("series path is required")
	}
	if indexed, ok := taterIndexedLocalFiles(cfg, cat, sourceIndex); ok {
		prefix := showPath + "/"
		items := make([]taterUsenetItem, 0)
		for _, file := range indexed {
			filePath := cleanLocalRelativePath(file.Path)
			if file.SourceIndex != sourceIndex || !strings.HasPrefix(filePath, prefix) {
				continue
			}
			items = append(items, taterIndexedLocalVideoItem(cfg, cat, file, baseURL, playerToken, "episode", withMarkers))
		}
		sort.SliceStable(items, func(i, j int) bool {
			return taterEpisodeSortKey(items[i].Path) < taterEpisodeSortKey(items[j].Path)
		})
		return items, nil
	}
	showAbs, err := safeLocalPath(root, showPath)
	if err != nil {
		return nil, err
	}

	items := []taterUsenetItem{}
	err = filepath.WalkDir(showAbs, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !isMediaExtension(filepath.Ext(name)) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		info, _ := entry.Info()
		size := int64(0)
		if info != nil {
			size = info.Size()
		}
		item := taterUsenetItem{
			Title:       cleanEpisodeTitle(strings.TrimSuffix(name, filepath.Ext(name))),
			Type:        "localFile",
			MediaType:   "episode",
			CategoryID:  "local:" + cat.ID,
			SourceIndex: sourceIndex,
			Path:        rel,
			StreamURL:   taterLocalStreamURL(baseURL, cat.ID, sourceIndex, rel, playerToken),
			SeekMode:    taterLocalSeekMode(cfg, filepath.Ext(name)),
			SizeBytes:   size,
			SizeText:    "EPISODE",
		}
		attachTaterLocalDuration(cfg, path, &item)
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool {
		return taterEpisodeSortKey(items[i].Path) < taterEpisodeSortKey(items[j].Path)
	})
	return items, nil
}

func taterEpisodeSortKey(relPath string) string {
	clean := filepath.ToSlash(cleanLocalRelativePath(relPath))
	search := localSeparatorPattern.ReplaceAllString(clean, " ")
	search = strings.ReplaceAll(search, "-", " ")
	if match := localEpisodePattern.FindStringSubmatch(search); len(match) >= 3 {
		season, _ := strconv.Atoi(match[1])
		episode, _ := strconv.Atoi(match[2])
		return fmt.Sprintf("%04d-%04d-%s", season, episode, strings.ToLower(clean))
	}
	return strings.ToLower(clean)
}

func loadTaterPlayStateStore(cfg *config.Config) (taterPlayStateStore, error) {
	taterPlayStateMu.Lock()
	defer taterPlayStateMu.Unlock()
	return loadTaterPlayStateStoreUnlocked(cfg)
}

func loadTaterPlayStateStoreUnlocked(cfg *config.Config) (taterPlayStateStore, error) {
	store := taterPlayStateStore{Items: map[string]taterPlayState{}}
	data, err := os.ReadFile(taterPlayStateStorePath(cfg))
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return store, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return store, nil
	}
	if err := json.Unmarshal(data, &store); err != nil {
		return taterPlayStateStore{Items: map[string]taterPlayState{}}, err
	}
	if store.Items == nil {
		store.Items = map[string]taterPlayState{}
	}
	return store, nil
}

func saveTaterPlayStateStore(cfg *config.Config, store taterPlayStateStore) error {
	taterPlayStateMu.Lock()
	defer taterPlayStateMu.Unlock()

	path := taterPlayStateStorePath(cfg)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func taterLocalPlayStateID(categoryID string, sourceIndex int, relPath string) string {
	categoryID = taterRawLocalCategoryID(categoryID)
	relPath = cleanLocalRelativePath(relPath)
	if categoryID == "" || relPath == "" {
		return ""
	}
	return "local:" + taterHashParts(categoryID, strconv.Itoa(sourceIndex), relPath)
}

func taterLocalSeriesStateID(categoryID string, sourceIndex int, relPath string) string {
	categoryID = taterRawLocalCategoryID(categoryID)
	showPath := taterSeriesKeyFromPath(relPath)
	if categoryID == "" || showPath == "" {
		return ""
	}
	return "local-series:" + taterHashParts(categoryID, strconv.Itoa(sourceIndex), showPath)
}

func taterSeriesKeyFromPath(relPath string) string {
	parts := strings.Split(cleanLocalRelativePath(relPath), "/")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[0])
}

func taterSeriesTitleFromPath(relPath string) string {
	return cleanShowTitle(taterSeriesKeyFromPath(relPath))
}

func taterRawLocalCategoryID(categoryID string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(categoryID), "local:"))
}

func taterHashParts(parts ...string) string {
	h := sha1.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
