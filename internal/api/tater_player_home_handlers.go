package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/version"
	"github.com/gofiber/fiber/v2"
)

const (
	taterPlayerHomeProtocolVersion = "1"
	taterPlayerHomeItemLimit       = 12
	taterPlayerArtworkMaximumBytes = 20 * 1024 * 1024
	taterPlayerHomeCacheTTL        = 5 * time.Minute
	taterPlayerHomeStaleTTL        = 15 * time.Minute
	taterPlayerHomeInitialWait     = 900 * time.Millisecond
	taterPlayerHomeIndexedWait     = 3 * time.Second
	taterPlayerHomeDetailWait      = 100 * time.Millisecond
)

type taterPlayerHomeCacheEntry struct {
	response  taterPlayerHomeResponse
	scope     string
	signature string
	expiresAt time.Time
}

type taterPlayerHomeRefresh struct {
	scope    string
	done     chan struct{}
	ready    chan struct{}
	preview  taterPlayerHomeResponse
	response taterPlayerHomeResponse
}

type taterPlayerHomeCapabilities struct {
	LocalMedia         bool `json:"localMedia"`
	Newznab            bool `json:"newznab"`
	TubeTV             bool `json:"tubeTV"`
	Commercials        bool `json:"commercials"`
	MidrollCommercials bool `json:"midrollCommercials"`
	TaterLink          bool `json:"taterLink"`
	HDRHLS             bool `json:"hdrHLS"`
}

type taterPlayerHomeHero struct {
	Personalized bool      `json:"personalized"`
	Eyebrow      string    `json:"eyebrow"`
	Message      string    `json:"message"`
	Assistant    string    `json:"assistantName"`
	GeneratedAt  time.Time `json:"generatedAt"`
}

type taterPlayerHomeProgram struct {
	Title           string    `json:"title"`
	Kind            string    `json:"kind,omitempty"`
	MediaType       string    `json:"mediaType,omitempty"`
	Poster          string    `json:"poster,omitempty"`
	Backdrop        string    `json:"backdrop,omitempty"`
	SeriesPoster    string    `json:"seriesPoster,omitempty"`
	SeasonPoster    string    `json:"seasonPoster,omitempty"`
	EpisodeStill    string    `json:"episodeStill,omitempty"`
	StartsAt        time.Time `json:"startsAt"`
	EndsAt          time.Time `json:"endsAt"`
	ProgressPercent float64   `json:"progressPercent,omitempty"`
}

type taterPlayerHomeChannel struct {
	Number    string                  `json:"number"`
	Title     string                  `json:"title"`
	StreamURL string                  `json:"streamUrl,omitempty"`
	LogoPath  string                  `json:"logoPath,omitempty"`
	LogoURL   string                  `json:"logoUrl,omitempty"`
	Now       *taterPlayerHomeProgram `json:"now,omitempty"`
	Next      *taterPlayerHomeProgram `json:"next,omitempty"`
}

type taterPlayerHomeResponse struct {
	ProtocolVersion  string                      `json:"protocolVersion"`
	ServerName       string                      `json:"serverName"`
	ServerVersion    string                      `json:"serverVersion"`
	GeneratedAt      time.Time                   `json:"generatedAt"`
	Capabilities     taterPlayerHomeCapabilities `json:"capabilities"`
	ContinueWatching []taterUsenetItem           `json:"continueWatching"`
	RecentlyAdded    []taterUsenetItem           `json:"recentlyAdded"`
	LiveChannels     []taterPlayerHomeChannel    `json:"liveChannels"`
	Libraries        []taterUsenetCategory       `json:"libraries"`
	Hero             *taterPlayerHomeHero        `json:"hero,omitempty"`
	Warnings         []string                    `json:"warnings,omitempty"`
}

type taterPlayerLibraryRow struct {
	Title string              `json:"title"`
	Entry taterUsenetCategory `json:"entry"`
	Items []taterUsenetItem   `json:"items"`
}

func (s *Server) handleTaterPlayerHome(c *fiber.Ctx) error {
	cfg, playerToken, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}

	baseURL := resolveBaseURL(c, "")
	if !c.QueryBool("include_live", true) {
		c.Set(fiber.HeaderCacheControl, "private, no-store")
		return RespondSuccess(c, s.taterPlayerHomeShelves(cfg, baseURL, playerToken))
	}
	return RespondSuccess(c, s.buildTaterPlayerHome(c.Context(), cfg, baseURL, playerToken, true, nil))
}

func newTaterPlayerHome(cfg *config.Config) taterPlayerHomeResponse {
	return taterPlayerHomeResponse{
		ProtocolVersion:  taterPlayerHomeProtocolVersion,
		ServerName:       "Tater Tube Server",
		ServerVersion:    version.Version,
		GeneratedAt:      time.Now().UTC(),
		ContinueWatching: []taterUsenetItem{},
		RecentlyAdded:    []taterUsenetItem{},
		LiveChannels:     []taterPlayerHomeChannel{},
		Libraries:        []taterUsenetCategory{},
		Warnings:         []string{},
		Capabilities:     taterPlayerCapabilities(cfg),
	}
}

func (s *Server) buildTaterPlayerHome(
	ctx context.Context, cfg *config.Config, baseURL, playerToken string,
	includeLive bool, publishPreview func(taterPlayerHomeResponse),
) taterPlayerHomeResponse {
	response := newTaterPlayerHome(cfg)
	var indexedPreview bool
	if publishPreview != nil && response.Capabilities.LocalMedia {
		_, indexedPreview = taterFreshLocalLibraryIndex(cfg)
	}

	store, err := loadTaterPlayStateStore(cfg)
	if err != nil {
		response.Warnings = append(response.Warnings, "Continue Watching is temporarily unavailable")
	} else {
		response.ContinueWatching = taterContinueWatchingRows(cfg, store, baseURL, playerToken, !indexedPreview, taterPlayerHomeItemLimit)
	}

	if response.Capabilities.LocalMedia {
		allItems, recentErr := taterBuildLocalDiscoverLibrary(cfg, baseURL, playerToken, true)
		if recentErr != nil {
			response.Warnings = append(response.Warnings, "Recently Added is temporarily unavailable")
		} else {
			recentlyAdded, batches := taterSelectLocalDiscoverItems(cfg, allItems, "local-discover:recent", taterPlayerHomeItemLimit)
			response.RecentlyAdded = taterBuildRecentlyAddedTVEpisodes(cfg, baseURL, playerToken, recentlyAdded, batches, false)
		}
		response.Libraries = taterLocalRootRowWithDiscover(cfg, taterLocalDiscoverRowsForItems(allItems)).Children
	}

	recentRows := taterPlayerRecentRows(response.RecentlyAdded)
	for _, rows := range recentRows {
		taterApplyLocalPlayStates(store, rows)
	}
	if indexedPreview {
		// Publish the real shelves before consulting sidecars, media mounts or
		// Tater Link. Keep the published cards immutable during enrichment.
		preview := response
		preview.ContinueWatching = slices.Clone(response.ContinueWatching)
		preview.RecentlyAdded = slices.Clone(response.RecentlyAdded)
		for i := range preview.RecentlyAdded {
			preview.RecentlyAdded[i].RecentItems = slices.Clone(preview.RecentlyAdded[i].RecentItems)
		}
		previewRows := append(taterPlayerRecentRows(preview.RecentlyAdded), preview.ContinueWatching)
		decorateTaterPlayerHomeArtwork(cfg, baseURL, playerToken, true, previewRows...)
		publishPreview(preview)
		for i := range response.ContinueWatching {
			taterApplyPlayStateMetadata(cfg, &response.ContinueWatching[i])
		}
	}
	for _, rows := range recentRows {
		for i := range rows {
			item := &rows[i]
			if item.Type != "localFile" {
				continue
			}
			if category, found := taterLocalMediaCategory(cfg, item.CategoryID); found {
				file := taterLocalLibraryFileIndex{SourceIndex: item.SourceIndex, Path: item.Path}
				item.CommercialBreaks, item.CreditsStartSeconds = taterMediaMarkersForIndexedFile(category, file)
			}
		}
	}
	decorateTaterPlayerHomeItems(cfg, baseURL, playerToken, append(recentRows, response.ContinueWatching)...)
	response.Capabilities.TaterLink, response.Hero = s.taterPlayerLinkedHero(ctx, response.GeneratedAt)

	// The modern player can request the local shelves without live-channel data
	// so artwork can begin loading before a large guide has been prepared and
	// personalized. Existing clients retain the combined response by default.
	if response.Capabilities.TubeTV && includeLive {
		channels, channelErr := taterPlayerHomeChannels(cfg, baseURL, playerToken, response.GeneratedAt)
		if channelErr != nil {
			response.Warnings = append(response.Warnings, "Tube TV is temporarily unavailable")
		} else {
			response.LiveChannels = channels
		}
	}
	return response
}

func taterPlayerRecentRows(items []taterUsenetItem) [][]taterUsenetItem {
	rows := [][]taterUsenetItem{items}
	for _, item := range items {
		if len(item.RecentItems) > 0 {
			rows = append(rows, item.RecentItems)
		}
	}
	return rows
}

func (s *Server) taterPlayerHomeShelves(cfg *config.Config, baseURL, playerToken string) taterPlayerHomeResponse {
	now := time.Now()
	key := taterPlayerHomeCacheKey(baseURL, playerToken)
	scope := taterPlayerHomeScope(cfg)
	signature := taterPlayerHomeSourceSignature(cfg)
	s.taterPlayerHomeCacheMu.Lock()
	entry, found := s.taterPlayerHomeCache[key]
	canServeCached := found && entry.scope == scope && now.Before(entry.expiresAt.Add(taterPlayerHomeStaleTTL))
	if canServeCached && now.Before(entry.expiresAt) && entry.signature == signature {
		s.taterPlayerHomeCacheMu.Unlock()
		return entry.response
	}
	refresh := s.taterPlayerHomeRefreshes[key]
	if refresh == nil {
		refresh = &taterPlayerHomeRefresh{scope: scope, done: make(chan struct{}), ready: make(chan struct{})}
		if s.taterPlayerHomeRefreshes == nil {
			s.taterPlayerHomeRefreshes = make(map[string]*taterPlayerHomeRefresh)
		}
		s.taterPlayerHomeRefreshes[key] = refresh
		// Fiber request strings can be reused after this handler returns.
		go s.refreshTaterPlayerHome(cfg, strings.Clone(baseURL), strings.Clone(playerToken), key, signature, refresh)
	}
	s.taterPlayerHomeCacheMu.Unlock()
	if canServeCached && entry.signature == signature {
		return entry.response
	}

	// A cold request with a scanned library can return usable shelves while
	// enrichment is still running. Allow time to decode a large index on the
	// first request, with a shorter deadline if the library hasn't been scanned.
	if refresh.scope == scope {
		wait := taterPlayerHomeInitialWait
		if taterLocalMediaEnabled(cfg) {
			if _, err := os.Stat(taterLocalLibraryIndexPath(cfg)); err == nil {
				wait = taterPlayerHomeIndexedWait
			}
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-refresh.done:
			return refresh.response
		case <-refresh.ready:
			details := time.NewTimer(taterPlayerHomeDetailWait)
			defer details.Stop()
			select {
			case <-refresh.done:
				return refresh.response
			case <-details.C:
			case <-timer.C:
			}
			return refresh.preview
		case <-timer.C:
			select {
			case <-refresh.ready:
				return refresh.preview
			default:
			}
		}
	}
	if canServeCached {
		return entry.response
	}
	response := newTaterPlayerHome(cfg)
	if response.Capabilities.LocalMedia {
		response.Libraries = taterLocalRootRowWithDiscover(cfg, nil).Children
	}
	return response
}

func (s *Server) refreshTaterPlayerHome(cfg *config.Config, baseURL, playerToken, key, signature string, refresh *taterPlayerHomeRefresh) {
	ctx := s.localLibraryScanCtx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	response := s.buildTaterPlayerHome(ctx, cfg, baseURL, playerToken, false, func(preview taterPlayerHomeResponse) {
		refresh.preview = preview
		close(refresh.ready)
	})
	// A library scan or playback update can finish while Home is being built.
	// Cache only responses that still match the source version they started on.
	cacheable := ctx.Err() == nil && len(response.Warnings) == 0 && signature == taterPlayerHomeSourceSignature(cfg)
	now := time.Now()
	s.taterPlayerHomeCacheMu.Lock()
	for cachedKey, cached := range s.taterPlayerHomeCache {
		if !now.Before(cached.expiresAt.Add(taterPlayerHomeStaleTTL)) {
			delete(s.taterPlayerHomeCache, cachedKey)
		}
	}
	if cacheable {
		if s.taterPlayerHomeCache == nil {
			s.taterPlayerHomeCache = make(map[string]taterPlayerHomeCacheEntry)
		}
		s.taterPlayerHomeCache[key] = taterPlayerHomeCacheEntry{
			response: response, scope: refresh.scope, signature: signature,
			expiresAt: now.Add(taterPlayerHomeCacheTTL),
		}
	}
	refresh.response = response
	delete(s.taterPlayerHomeRefreshes, key)
	close(refresh.done)
	s.taterPlayerHomeCacheMu.Unlock()
}

func taterPlayerHomeCacheKey(baseURL, playerToken string) string {
	tokenDigest := sha256.Sum256([]byte(strings.TrimSpace(playerToken)))
	return strings.TrimRight(baseURL, "/") + "|" + fmt.Sprintf("%x", tokenDigest[:])
}

func taterPlayerHomeScope(cfg *config.Config) string {
	return fmt.Sprintf("%s|%v|%s|%s", taterLocalLibraryFingerprint(cfg), taterPlayerCapabilities(cfg),
		taterLocalLibraryIndexPath(cfg), taterPlayStateStorePath(cfg))
}

func taterPlayerHomeSourceSignature(cfg *config.Config) string {
	var parts []string
	for _, path := range []string{
		taterLocalLibraryIndexPath(cfg),
		taterPlayStateStorePath(cfg),
	} {
		info, err := os.Stat(path)
		if err != nil {
			parts = append(parts, path+":missing")
			continue
		}
		parts = append(parts, fmt.Sprintf(
			"%s:%d:%d", path, info.Size(), info.ModTime().UnixNano(),
		))
	}
	return strings.Join(parts, "|")
}

func (s *Server) taterPlayerLinkedHero(ctx context.Context, now time.Time) (bool, *taterPlayerHomeHero) {
	if s.queueRepo == nil {
		return false, nil
	}
	connections, err := s.queueRepo.ListTaterCoreConnections(ctx)
	if err != nil {
		return false, nil
	}
	connected := false
	for _, connection := range connections {
		if !connection.RevokedAt.Valid {
			connected = true
			break
		}
	}
	if !connected {
		return false, nil
	}

	batch, _, err := s.queueRepo.GetActiveTaterRecommendations(
		ctx, taterDefaultProfileID, now,
	)
	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil || batch == nil {
		return true, nil
	}
	message := cleanTaterText(batch.Summary)
	if message == "" {
		return true, nil
	}
	assistant := cleanTaterAssistantFirstName(batch.AssistantName)
	if assistant == "" {
		assistant = "Tater"
	}
	return true, &taterPlayerHomeHero{
		Personalized: true,
		Eyebrow:      "TATER LINK  •  PICKED FOR YOU",
		Message:      message,
		Assistant:    assistant,
		GeneratedAt:  batch.GeneratedAt,
	}
}

func (s *Server) handleTaterPlayerLibrary(c *fiber.Ctx) error {
	cfg, playerToken, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	rows := []taterPlayerLibraryRow{}
	if !taterLocalMediaEnabled(cfg) {
		return RespondSuccess(c, fiber.Map{"rows": rows})
	}

	baseURL := resolveBaseURL(c, "")
	shuffleSeed := strings.TrimSpace(c.Query("shuffle_seed"))
	if len(shuffleSeed) > 128 {
		shuffleSeed = shuffleSeed[:128]
	}
	continueWatching, err := taterBrowseContinueWatchingItems(cfg, baseURL, playerToken, true, taterPlayerHomeItemLimit)
	if err == nil && len(continueWatching) > 0 {
		rows = append(rows, taterPlayerLibraryRow{
			Title: "Continue Watching",
			Entry: taterUsenetCategory{Type: "continue", Title: "Continue Watching"},
			Items: continueWatching,
		})
	}

	allItems, err := taterBuildLocalDiscoverLibrary(cfg, baseURL, playerToken, true)
	if err != nil {
		return RespondServiceUnavailable(c, "Failed to load player library", err.Error())
	}
	allItems = taterAttachLocalPlayStates(cfg, allItems)
	for _, def := range taterLocalDiscoverDefinitions() {
		items := taterFilterLocalDiscoverItems(allItems, def.ID)
		if len(items) == 0 {
			continue
		}
		if taterPlayerLibraryShuffleEligible(def.ID) {
			taterShufflePlayerLibraryItems(items, shuffleSeed, def.ID)
		}
		items = limitTaterPlayerHomeItems(items)
		rows = append(rows, taterPlayerLibraryRow{
			Title: def.Title,
			Entry: taterUsenetCategory{
				ID: def.ID, Type: "localDiscover", Title: def.Title, Detail: def.Detail,
			},
			Items: items,
		})
	}

	for _, category := range cfg.LocalMedia.Categories {
		if !taterLocalLibraryEnabled(category) ||
			strings.EqualFold(strings.TrimSpace(category.LibraryType), "music") {
			continue
		}
		categoryID := strings.TrimSpace(category.ID)
		title := cleanTaterText(category.Name)
		if categoryID == "" || title == "" {
			continue
		}
		items := []taterUsenetItem{}
		for _, item := range allItems {
			if taterRawLocalCategoryID(item.CategoryID) == categoryID {
				items = append(items, item)
			}
		}
		if len(items) == 0 {
			continue
		}
		items = limitTaterPlayerHomeItems(items)
		rows = append(rows, taterPlayerLibraryRow{
			Title: title,
			Entry: taterUsenetCategory{
				ID: "local:" + categoryID, Type: "local", Title: title, Detail: "LOCAL",
			},
			Items: items,
		})
	}

	shelves := make([][]taterUsenetItem, 0, len(rows))
	for _, row := range rows {
		shelves = append(shelves, row.Items)
	}
	decorateTaterPlayerHomeItems(cfg, baseURL, playerToken, shelves...)
	return RespondSuccess(c, fiber.Map{"rows": rows})
}

func taterPlayerCapabilities(cfg *config.Config) taterPlayerHomeCapabilities {
	capabilities := taterPlayerHomeCapabilities{
		LocalMedia: taterLocalMediaEnabled(cfg),
		Newznab:    taterNewznabEnabled(cfg),
		TubeTV:     taterTubeTVEnabled(cfg),
		HDRHLS:     true,
	}
	if cfg != nil {
		capabilities.Commercials = capabilities.TubeTV &&
			(cfg.TubeTV.CommercialsEnabled == nil || *cfg.TubeTV.CommercialsEnabled)
		capabilities.MidrollCommercials = capabilities.Commercials &&
			cfg.TubeTV.MidrollCommercials != nil && *cfg.TubeTV.MidrollCommercials
	}
	return capabilities
}

func limitTaterPlayerHomeItems(items []taterUsenetItem) []taterUsenetItem {
	if len(items) > taterPlayerHomeItemLimit {
		return items[:taterPlayerHomeItemLimit]
	}
	return items
}

func taterPlayerLibraryShuffleEligible(discoverID string) bool {
	key := strings.TrimPrefix(strings.TrimSpace(discoverID), "local-discover:")
	return strings.HasPrefix(key, "genre:")
}

func taterShufflePlayerLibraryItems(items []taterUsenetItem, seed, rowID string) {
	seed = strings.TrimSpace(seed)
	if len(items) < 2 || seed == "" {
		return
	}
	if len(seed) > 128 {
		seed = seed[:128]
	}
	type shuffledItem struct {
		item taterUsenetItem
		key  string
	}
	shuffled := make([]shuffledItem, len(items))
	for index, item := range items {
		identity := strings.Join([]string{
			seed,
			rowID,
			item.CategoryID,
			strconv.Itoa(item.SourceIndex),
			item.Path,
			item.Key,
			item.Title,
		}, "\x00")
		digest := sha256.Sum256([]byte(identity))
		shuffled[index] = shuffledItem{item: item, key: string(digest[:])}
	}
	sort.SliceStable(shuffled, func(i, j int) bool {
		if shuffled[i].key != shuffled[j].key {
			return shuffled[i].key < shuffled[j].key
		}
		return strings.ToLower(shuffled[i].item.Title) < strings.ToLower(shuffled[j].item.Title)
	})
	for index := range shuffled {
		items[index] = shuffled[index].item
	}
}

func taterPlayerHomeChannels(cfg *config.Config, baseURL, playerToken string, now time.Time) ([]taterPlayerHomeChannel, error) {
	guide, ok := taterTVCachedGuide(cfg)
	if !ok {
		return nil, fmt.Errorf("tube TV guide is being prepared")
	}
	elapsed := now.Sub(guide.StartedAt).Seconds()
	channels := make([]taterPlayerHomeChannel, 0, len(guide.Channels))
	for _, channel := range guide.Channels {
		row := taterPlayerHomeChannel{
			Number:    channel.Number,
			Title:     channel.Title,
			StreamURL: taterTVChannelStreamURL(baseURL, channel.Number, playerToken),
			LogoPath:  channel.LogoPath,
			LogoURL:   taterTVChannelLogoURL(baseURL, channel.Number, playerToken, channel.LogoPath),
		}
		currentIndex := -1
		nextIndex := -1
		for index, program := range channel.Schedule {
			start := rowFloat(program, "start")
			end := rowFloat(program, "end")
			if start <= elapsed && elapsed < end {
				currentIndex = index
				if index+1 < len(channel.Schedule) {
					nextIndex = index + 1
				}
				break
			}
			if start > elapsed {
				nextIndex = index
				break
			}
		}
		if currentIndex >= 0 {
			row.Now = taterPlayerHomeProgramFromSchedule(cfg, baseURL, playerToken, guide.StartedAt, channel.Schedule[currentIndex], elapsed)
		}
		if nextIndex >= 0 {
			row.Next = taterPlayerHomeProgramFromSchedule(cfg, baseURL, playerToken, guide.StartedAt, channel.Schedule[nextIndex], elapsed)
		}
		channels = append(channels, row)
		if len(channels) == taterPlayerHomeItemLimit {
			break
		}
	}
	return channels, nil
}

func taterPlayerHomeProgramFromSchedule(cfg *config.Config, baseURL, playerToken string, guideStart time.Time, row map[string]any, elapsed float64) *taterPlayerHomeProgram {
	if row == nil {
		return nil
	}
	start := rowFloat(row, "start")
	end := rowFloat(row, "end")
	program := &taterPlayerHomeProgram{
		Title:     rowString(row, "title"),
		Kind:      rowString(row, "kind"),
		MediaType: rowString(row, "mediaType"),
		StartsAt:  guideStart.Add(time.Duration(start * float64(time.Second))).UTC(),
		EndsAt:    guideStart.Add(time.Duration(end * float64(time.Second))).UTC(),
	}
	if program.Title == "" {
		program.Title = "Tater Tube"
	}
	if end > start && elapsed >= start && elapsed < end {
		program.ProgressPercent = ((elapsed - start) / (end - start)) * 100
	}
	item := taterUsenetItem{
		MediaType:    program.MediaType,
		Poster:       rowString(row, "poster"),
		Backdrop:     rowString(row, "backdrop"),
		SeriesPoster: rowString(row, "seriesPoster"),
		SeasonPoster: rowString(row, "seasonPoster"),
		EpisodeStill: rowString(row, "episodeStill"),
		CategoryID:   rowString(row, "categoryId"),
		SourceIndex:  int(rowFloat(row, "sourceIndex")),
		Path:         rowString(row, "path"),
	}
	if item.MediaType == "" {
		item.MediaType = program.Kind
	}
	items := []taterUsenetItem{item}
	decorateTaterPlayerHomeItems(cfg, baseURL, playerToken, items)
	program.Poster = items[0].Poster
	program.Backdrop = items[0].Backdrop
	program.SeriesPoster = items[0].SeriesPoster
	program.SeasonPoster = items[0].SeasonPoster
	program.EpisodeStill = items[0].EpisodeStill
	return program
}

func decorateTaterPlayerHomeItems(cfg *config.Config, baseURL, playerToken string, shelves ...[]taterUsenetItem) {
	decorateTaterPlayerHomeArtwork(cfg, baseURL, playerToken, false, shelves...)
}

func decorateTaterPlayerHomeArtwork(cfg *config.Config, baseURL, playerToken string, indexedOnly bool, shelves ...[]taterUsenetItem) {
	// Home and library responses must not probe every media directory while the
	// client is waiting. Network-mounted libraries can turn a handful of
	// os.Stat/ReadDir calls per card into a multi-second response. A fresh scan
	// index is authoritative for player-card artwork; the artwork endpoint can
	// resolve and serve the actual file later when the client requests it.
	var indexedVideos map[string]*taterLocalVideoIndex
	var indexedFiles map[string]*taterLocalLibraryFileIndex
	if index, ok := taterFreshLocalLibraryIndex(cfg); ok {
		indexedVideos = make(map[string]*taterLocalVideoIndex, len(index.Videos))
		for i := range index.Videos {
			video := &index.Videos[i]
			indexedVideos[video.ID] = video
		}
		indexedFiles = make(map[string]*taterLocalLibraryFileIndex, len(index.Files))
		for i := range index.Files {
			file := &index.Files[i]
			indexedFiles[file.Key] = file
		}
	}
	artworkURL := func(item *taterUsenetItem, kind string) string {
		if indexedURL, handled := taterPlayerIndexedLocalArtworkURL(
			indexedVideos, cfg, baseURL, playerToken,
			item.CategoryID, item.SourceIndex, item.Path, kind,
		); handled || indexedOnly {
			return indexedURL
		}
		return taterPlayerAvailableLocalArtworkURL(
			cfg, baseURL, playerToken,
			item.CategoryID, item.SourceIndex, item.Path, kind,
		)
	}

	decorate := func(item *taterUsenetItem) {
		if cfg == nil {
			item.HasArtwork = strings.TrimSpace(item.Poster) != ""
			return
		}
		if path := cleanLocalRelativePath(item.Path); path != "" {
			fileKey := taterLocalLibraryFileKey(
				taterRawLocalCategoryID(item.CategoryID), item.SourceIndex, path,
			)
			if file, ok := indexedFiles[fileKey]; ok {
				if item.DurationSeconds <= 0 {
					attachTaterDuration(item, file.DurationSeconds)
				}
				item.VideoWidth = file.VideoWidth
				item.VideoHeight = file.VideoHeight
				item.VideoCodec = file.VideoCodec
				item.VideoProfile = file.VideoProfile
				item.VideoRange = file.VideoRange
				item.AudioCodec = file.AudioCodec
				item.AudioProfile = file.AudioProfile
				item.AudioChannels = file.AudioChannels
				item.AudioLayout = file.AudioChannelLayout
			}
		}
		category, categoryFound := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(item.CategoryID))
		isTV := categoryFound && strings.EqualFold(strings.TrimSpace(category.LibraryType), "tv")
		if strings.TrimSpace(item.Backdrop) == "" {
			item.Backdrop = artworkURL(item, "backdrop")
		}
		if isTV {
			item.SeriesPoster = artworkURL(item, "series-poster")
			mediaType := strings.ToLower(strings.TrimSpace(item.MediaType))
			if mediaType == "season" || mediaType == "episode" {
				item.SeasonPoster = artworkURL(item, "season-poster")
			}
			if mediaType == "episode" {
				item.EpisodeStill = artworkURL(item, "episode-still")
			}
			if strings.TrimSpace(item.Poster) == "" {
				for _, candidate := range []string{item.EpisodeStill, item.SeasonPoster, item.SeriesPoster} {
					if strings.TrimSpace(candidate) != "" {
						item.Poster = candidate
						break
					}
				}
			}
		}
		if strings.TrimSpace(item.Poster) == "" {
			item.Poster = artworkURL(item, "poster")
		}
		item.HasArtwork = item.Poster != ""
	}
	for _, items := range shelves {
		for i := range items {
			decorate(&items[i])
		}
	}
}

// taterPlayerIndexedLocalArtworkURL resolves whether the scan index knows
// enough to answer an artwork lookup without touching a media mount. The
// handled result is true even when the indexed answer is "no artwork" so the
// request path does not fall back to synchronous filesystem discovery.
func taterPlayerIndexedLocalArtworkURL(
	indexedVideos map[string]*taterLocalVideoIndex,
	cfg *config.Config,
	baseURL, playerToken, categoryID string,
	sourceIndex int,
	relPath, kind string,
) (string, bool) {
	if indexedVideos == nil || cfg == nil {
		return "", false
	}
	category, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(categoryID))
	if !ok {
		return "", false
	}
	libraryType := strings.ToLower(strings.TrimSpace(category.LibraryType))
	if libraryType != "movies" && libraryType != "tv" {
		return "", false
	}

	normalizedKind := taterPlayerArtworkKind(kind)
	mediaType := "movie"
	mediaPath := cleanLocalRelativePath(relPath)
	if libraryType == "tv" {
		parts := strings.Split(mediaPath, "/")
		if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
			return "", true
		}
		mediaType = "show"
		mediaPath = parts[0]
	}
	mediaID := taterVideoMediaID(category.ID, sourceIndex, mediaType, mediaPath)
	video, found := indexedVideos[mediaID]
	if !found || !video.HasArtwork || strings.TrimSpace(video.ArtworkRef) == "" {
		return "", true
	}

	artworkURL := taterPlayerLocalArtworkURLForKind(
		baseURL, playerToken, categoryID, sourceIndex, relPath, normalizedKind,
	)
	// The index records the canonical movie/show poster. Variant requests are
	// intentionally left on the normal daily cache policy because their exact
	// file timestamp is not recorded. The artwork endpoint resolves the desired
	// variant lazily and falls back to the indexed poster when it is absent.
	if normalizedKind != "poster" && normalizedKind != "series-poster" {
		return artworkURL, true
	}
	version := video.ArtworkUpdated
	if version <= 0 {
		version = video.ModifiedUnix
	}
	if version <= 0 {
		return artworkURL, true
	}
	u, err := url.Parse(artworkURL)
	if err != nil {
		return artworkURL, true
	}
	query := u.Query()
	query.Set("v", strconv.FormatInt(version, 10))
	u.RawQuery = query.Encode()
	return u.String(), true
}

func taterPlayerLocalArtworkURLForKind(baseURL, playerToken, categoryID string, sourceIndex int, relPath, kind string) string {
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/v1/player/artwork/local")
	if err != nil {
		return ""
	}
	query := u.Query()
	query.Set("category_id", taterRawLocalCategoryID(categoryID))
	query.Set("source", strconv.Itoa(sourceIndex))
	query.Set("path", cleanLocalRelativePath(relPath))
	if playerToken != "" {
		query.Set("player_token", playerToken)
	}
	normalizedKind := taterPlayerArtworkKind(kind)
	if normalizedKind != "poster" {
		query.Set("kind", normalizedKind)
	}
	switch normalizedKind {
	case "backdrop", "episode-still":
		query.Set("thumbnail", "wide")
	default:
		query.Set("thumbnail", "poster")
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func taterPlayerLocalArtworkPath(cfg *config.Config, categoryID string, sourceIndex int, relPath string) (string, bool) {
	return taterPlayerLocalArtworkPathForKind(cfg, categoryID, sourceIndex, relPath, "poster")
}

func taterPlayerArtworkKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "backdrop", "series-poster", "season-poster", "episode-still":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return "poster"
	}
}

func taterPlayerAvailableLocalArtworkURL(
	cfg *config.Config,
	baseURL, playerToken, categoryID string,
	sourceIndex int,
	relPath, kind string,
) string {
	if cfg == nil {
		return ""
	}
	normalizedKind := taterPlayerArtworkKind(kind)
	artworkPath := ""
	found := false
	if normalizedKind == "poster" || normalizedKind == "series-poster" {
		if category, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(categoryID)); ok {
			artworkPath, found = taterStoredVideoArtworkPath(cfg, category, sourceIndex, relPath)
		}
	}
	if !found {
		artworkPath, found = taterPlayerLocalArtworkPathForKind(cfg, categoryID, sourceIndex, relPath, normalizedKind)
	}
	if !found {
		return ""
	}
	artworkURL := taterPlayerLocalArtworkURLForKind(baseURL, playerToken, categoryID, sourceIndex, relPath, normalizedKind)
	info, err := os.Stat(artworkPath)
	if err != nil || !info.Mode().IsRegular() {
		return artworkURL
	}
	u, err := url.Parse(artworkURL)
	if err != nil {
		return artworkURL
	}
	query := u.Query()
	query.Set("v", fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size()))
	u.RawQuery = query.Encode()
	return u.String()
}

func taterPlayerLocalArtworkPathForKind(cfg *config.Config, categoryID string, sourceIndex int, relPath, kind string) (string, bool) {
	if cfg == nil || strings.TrimSpace(categoryID) == "" {
		return "", false
	}
	category, ok := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(categoryID))
	if !ok {
		return "", false
	}
	paths := taterLocalMediaCategoryPaths(category)
	if sourceIndex < 0 || sourceIndex >= len(paths) {
		return "", false
	}
	target, err := safeLocalPath(paths[sourceIndex], relPath)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(target)
	if err != nil || info == nil {
		return "", false
	}
	kind = taterPlayerArtworkKind(kind)
	directory := target
	base := filepath.Base(target)
	if !info.IsDir() {
		directory = filepath.Dir(target)
		base = strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
	}
	parts := strings.Split(cleanLocalRelativePath(relPath), "/")
	showDirectory := directory
	if strings.EqualFold(strings.TrimSpace(category.LibraryType), "tv") && len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
		if resolved, showErr := safeLocalPath(paths[sourceIndex], parts[0]); showErr == nil {
			showDirectory = resolved
		}
	}
	switch kind {
	case "backdrop":
		return taterPlayerArtworkNamedInDirectory(showDirectory, []string{
			"backdrop", "fanart", "background", "landscape", "thumb", "banner",
		})
	case "series-poster":
		return taterPlayerArtworkInDirectory(showDirectory, filepath.Base(showDirectory))
	case "season-poster":
		seasonDirectory := directory
		if len(parts) >= 2 {
			if resolved, seasonErr := safeLocalPath(paths[sourceIndex], filepath.ToSlash(filepath.Join(parts[0], parts[1]))); seasonErr == nil {
				seasonDirectory = resolved
			}
		}
		return taterPlayerArtworkInDirectory(seasonDirectory, filepath.Base(seasonDirectory))
	case "episode-still":
		if info.IsDir() {
			return "", false
		}
		return taterPlayerArtworkNamedInDirectory(directory, []string{
			strings.ToLower(base) + "-thumb",
			strings.ToLower(base) + "-landscape",
			strings.ToLower(base) + "-still",
			strings.ToLower(base),
		})
	}
	if strings.EqualFold(strings.TrimSpace(category.LibraryType), "movies") &&
		!info.IsDir() && taterVideoMediaFilesInDirectory(directory) > 1 {
		// A shared movies folder may contain poster.jpg for another title.
		return taterPlayerArtworkNamedInDirectory(directory, []string{
			strings.ToLower(base), strings.ToLower(base) + "-poster",
			strings.ToLower(base) + "-cover", strings.ToLower(base) + "-default",
			strings.ToLower(base) + "-movie",
		})
	}
	if path, found := taterPlayerArtworkInDirectory(directory, base); found {
		return path, true
	}
	if strings.EqualFold(strings.TrimSpace(category.LibraryType), "tv") {
		if showDirectory != directory {
			if path, found := taterPlayerArtworkInDirectory(showDirectory, filepath.Base(showDirectory)); found {
				return path, true
			}
		}
	}
	return "", false
}

func taterPlayerArtworkInDirectory(directory, base string) (string, bool) {
	desired := []string{
		strings.ToLower(base),
		strings.ToLower(base) + "-poster",
		strings.ToLower(base) + "-cover",
		strings.ToLower(base) + "-default",
		strings.ToLower(base) + "-movie",
		strings.ToLower(base) + "-show",
		"poster",
		"folder",
		"cover",
		"default",
		"movie",
		"show",
	}
	return taterPlayerArtworkNamedInDirectory(directory, desired)
}

func taterPlayerArtworkNamedInDirectory(directory string, desired []string) (string, bool) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", false
	}
	for _, name := range desired {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			extension := strings.ToLower(filepath.Ext(entry.Name()))
			if !isTaterArtworkImageExtension(extension) || strings.ToLower(strings.TrimSuffix(entry.Name(), extension)) != name {
				continue
			}
			path := filepath.Join(directory, entry.Name())
			artworkInfo, statErr := os.Stat(path)
			if statErr == nil && artworkInfo != nil && artworkInfo.Mode().IsRegular() && artworkInfo.Size() <= taterPlayerArtworkMaximumBytes {
				return path, true
			}
		}
	}
	return "", false
}

func (s *Server) handleTaterPlayerLocalArtwork(c *fiber.Ctx) error {
	if playerToken := strings.TrimSpace(c.Query("player_token")); playerToken != "" && strings.TrimSpace(c.Get(fiber.HeaderAuthorization)) == "" {
		c.Request().Header.Set(fiber.HeaderAuthorization, "Bearer "+playerToken)
	}
	cfg, _, ok := s.taterAuthorizedConfig(c)
	if !ok {
		return nil
	}
	categoryID := strings.TrimSpace(c.Query("category_id"))
	sourceIndex := parseTaterInt(c.Query("source"), -1)
	relPath := cleanLocalRelativePath(c.Query("path"))
	kind := taterPlayerArtworkKind(c.Query("kind"))
	artworkPath := ""
	found := false
	if kind == "poster" || kind == "series-poster" {
		category, categoryFound := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(categoryID))
		if categoryFound {
			artworkPath, found = taterStoredVideoArtworkPath(cfg, category, sourceIndex, relPath)
		}
	}
	if !found {
		artworkPath, found = taterPlayerLocalArtworkPathForKind(cfg, categoryID, sourceIndex, relPath, kind)
	}
	if !found && kind != "poster" {
		// A prepared menu may optimistically request a wide or episode-specific
		// variant based on its indexed poster. Keep that request useful even when
		// the optional variant is missing.
		if category, categoryFound := taterLocalMediaCategory(cfg, taterRawLocalCategoryID(categoryID)); categoryFound {
			artworkPath, found = taterStoredVideoArtworkPath(cfg, category, sourceIndex, relPath)
		}
		if !found {
			artworkPath, found = taterPlayerLocalArtworkPathForKind(
				cfg, categoryID, sourceIndex, relPath, "poster",
			)
		}
	}
	if !found {
		return RespondNotFound(c, "Local media artwork", fmt.Sprintf("%s:%d:%s", categoryID, sourceIndex, relPath))
	}
	thumbnailMode := strings.ToLower(strings.TrimSpace(c.Query("thumbnail")))
	if thumbnailMode != "" && thumbnailMode != "0" && thumbnailMode != "false" {
		maximumWidth, maximumHeight := taterArtworkThumbnailWidth, taterArtworkThumbnailHeight
		switch thumbnailMode {
		case "wide":
			maximumWidth, maximumHeight = taterArtworkWideWidth, taterArtworkWideHeight
		case "poster":
			maximumWidth, maximumHeight = taterArtworkPosterWidth, taterArtworkPosterHeight
		}
		if thumbnail, thumbnailErr := taterArtworkThumbnailSized(
			artworkPath, maximumWidth, maximumHeight); thumbnailErr == nil {
			c.Set(fiber.HeaderContentType, "image/jpeg")
			if strings.TrimSpace(c.Query("v")) != "" {
				c.Set(fiber.HeaderCacheControl, "private, max-age=31536000, immutable")
			} else {
				c.Set(fiber.HeaderCacheControl, "private, max-age=86400")
			}
			return c.Send(thumbnail)
		}
	}
	switch strings.ToLower(filepath.Ext(artworkPath)) {
	case ".jpg", ".jpeg":
		c.Set(fiber.HeaderContentType, "image/jpeg")
	case ".png":
		c.Set(fiber.HeaderContentType, "image/png")
	case ".webp":
		c.Set(fiber.HeaderContentType, "image/webp")
	}
	if strings.TrimSpace(c.Query("v")) != "" {
		c.Set(fiber.HeaderCacheControl, "private, max-age=31536000, immutable")
	} else {
		c.Set(fiber.HeaderCacheControl, "private, max-age=86400")
	}
	return c.SendFile(artworkPath, false)
}
