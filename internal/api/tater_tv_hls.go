package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/TaterTotterson/tater-tube-server/internal/nzbfilesystem"
)

const (
	taterTVHLSSegmentSeconds    = 2
	taterTVHLSInitialSegments   = 6
	taterTVHLSLiveStartSegments = 2
	taterTVHLSRunWindow         = 12 * time.Hour
	// Keep a full minute in the live manifest. TV clients may temporarily stop
	// polling while they refill their own decoder buffer; a twelve-segment
	// window left too little room for them to resume without jumping forward.
	taterTVHLSPlaylistLimit = 30
	// Retain one extra playlist window on disk so a client fetching from the
	// previous manifest can finish without allowing a long-running channel to
	// accumulate every segment it has ever produced.
	taterTVHLSSegmentFileLimit = taterTVHLSPlaylistLimit * 2
	taterTVHLSFirstWait        = 30 * time.Second
	// Guide maintenance and brief client/network stalls must not tear down an
	// otherwise healthy live channel. Player ownership still stops a session
	// immediately when the user changes channels or ends playback.
	taterTVHLSIdleTimeout = 90 * time.Second
	// Keep a short player-level tombstone after an explicit stop. AVPlayer can
	// issue one last playlist reload while it is tearing down; without this
	// guard that request creates a brand-new encoder after the player has left.
	taterTVHLSStoppedPlayerTTL = 2 * time.Minute
	// Leave slightly more than one 48 kHz AAC/video frame between independently
	// muxed items so encoder padding cannot make the next DTS overlap the last.
	taterTVHLSTimestampGuardSeconds = 0.050
)

var errTaterTVHLSIdle = errors.New("Tube TV HLS session idle")

var taterTVFFmpegFilterCache sync.Map

// Every playback plan carries the server process generation that created it.
// A cached playlist URL from before a quick restart must not be able to start a
// channel encoder in the new process.
var taterTVHLSBootID = strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.Itoa(os.Getpid())

type taterTVHLSManager struct {
	mu             sync.Mutex
	sessions       map[string]*taterTVHLSSession
	playerSessions map[string]string
	stoppedPlayers map[string]time.Time
}

type taterTVHLSSession struct {
	key               string
	publicID          string
	number            string
	profileID         string
	requestedAccel    string
	ffmpegPath        string
	cfg               *config.Config
	transcodeCfg      config.TranscodingConfig
	profile           transcodeProfile
	accel             string
	preferredCodec    string
	effectiveAccel    string
	hardwareDevice    string
	videoCodec        string
	audioChannels     int
	clientLogoOverlay bool
	hdrFormats        []string
	outputVideoRange  string
	outputFrameRate   string
	channel           taterTVChannel
	guideStartedAt    time.Time
	sessionStartedAt  time.Time
	root              string
	cancel            context.CancelFunc
	runDone           chan struct{}
	cleanupOnce       sync.Once

	mu             sync.Mutex
	segments       []taterTVHLSSegment
	seen           map[string]bool
	prunedSegments int
	done           bool
	err            error
	accessed       time.Time
}

type taterTVHLSSegment struct {
	Sequence      int64
	Duration      float64
	Path          string
	InitPath      string
	Discontinuity bool
	Title         string
	Kind          string
}

type taterTVParsedHLSSegment struct {
	Duration float64
	File     string
	InitFile string
}

var globalTaterTVHLS = &taterTVHLSManager{
	sessions:       map[string]*taterTVHLSSession{},
	playerSessions: map[string]string{},
	stoppedPlayers: map[string]time.Time{},
}

func taterTVResetHLS() {
	globalTaterTVHLS.mu.Lock()
	defer globalTaterTVHLS.mu.Unlock()
	for _, session := range globalTaterTVHLS.sessions {
		session.stop()
	}
	globalTaterTVHLS.sessions = map[string]*taterTVHLSSession{}
	globalTaterTVHLS.playerSessions = map[string]string{}
	globalTaterTVHLS.stoppedPlayers = map[string]time.Time{}
}

func (h *TaterTVStreamHandler) serveHLSPlaylist(w http.ResponseWriter, r *http.Request) {
	session, playerToken, ok := h.prepareHLSSession(w, r)
	if !ok {
		return
	}
	deadline := time.Now().Add(taterTVHLSFirstWait)
	for time.Now().Before(deadline) {
		if taterTVHLSInitialPlaylistReady(session) || session.finished() {
			break
		}
		// The playlist request is still active while the initial live window is
		// being prepared, so do not let the session's idle monitor stop FFmpeg.
		session.touch()
		time.Sleep(200 * time.Millisecond)
	}
	if !taterTVHLSInitialPlaylistReady(session) {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Tube TV stream is still preparing", http.StatusServiceUnavailable)
		return
	}

	playlist := session.playlist(playerToken)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(playlist))
}

func taterTVHLSInitialPlaylistReady(session *taterTVHLSSession) bool {
	return session != nil && session.segmentCount() >= taterTVHLSInitialSegments
}

func (h *TaterTVStreamHandler) serveHLSSegment(w http.ResponseWriter, r *http.Request) {
	cfg, _, player, ok := h.authorizeTaterTVRequest(w, r)
	if !ok {
		return
	}
	number := taterTVChannelNumberFromPath(r.URL.Path)
	sessionID, relPath, ok := taterTVHLSSegmentPath(r.URL.Path)
	if !ok || number == "" {
		http.Error(w, "Segment not found", http.StatusNotFound)
		return
	}
	profileID, _ := taterTVRequestedTranscodeProfile(cfg, r)
	requestedAccel := h.requestedHLSAccel(cfg, r)
	clientLogoOverlay := taterTVClientLogoOverlayRequested(r)
	audioChannels := taterTVRequestedHLSAudioChannels(r)
	key := taterTVHLSKey(
		number, sessionID, profileID, requestedAccel, requestedTranscodeCodec(r),
		clientLogoOverlay, taterTVRequestedHDRFormats(r), audioChannels,
		taterTVRequestedOutputVideoRange(r), taterTVRequestedOutputFrameRate(r),
	)
	if !globalTaterTVHLS.playerBoundTo(player.ID, key) {
		http.Error(w, "HLS session not found", http.StatusNotFound)
		return
	}
	session := globalTaterTVHLS.get(key)
	if session == nil {
		http.Error(w, "HLS session not found", http.StatusNotFound)
		return
	}
	path, err := safeLocalPath(session.root, relPath)
	if err != nil {
		http.Error(w, "Invalid segment path", http.StatusBadRequest)
		return
	}
	stat, err := os.Stat(path)
	if err != nil || stat.IsDir() {
		http.Error(w, "Segment not found", http.StatusNotFound)
		return
	}
	session.touch()
	h.recordHLSPlayback(r, session, player, stat.Size())
	contentType, supported := taterHLSSegmentContentType(filepath.Base(path))
	if !supported {
		http.Error(w, "Segment type is unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (h *TaterTVStreamHandler) prepareHLSSession(w http.ResponseWriter, r *http.Request) (*taterTVHLSSession, string, bool) {
	cfg, playerToken, player, ok := h.authorizeTaterTVRequest(w, r)
	if !ok {
		return nil, "", false
	}
	if !taterTVHLSRequestMatchesCurrentBoot(r) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Tube TV playback session expired", http.StatusGone)
		return nil, "", false
	}
	if globalTaterTVHLS.playerRecentlyStopped(player.ID) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Tube TV playback has stopped", http.StatusGone)
		return nil, "", false
	}
	number := taterTVChannelNumberFromPath(r.URL.Path)
	if number == "" {
		http.Error(w, "Channel number required", http.StatusBadRequest)
		return nil, "", false
	}
	if !taterTubeTVEnabled(cfg) {
		http.Error(w, "Tube TV is not enabled", http.StatusServiceUnavailable)
		return nil, "", false
	}
	// A live playlist must never wait behind guide generation. Library changes
	// can take several seconds to fold into a twelve-hour guide; the player is
	// already bound to a stable channel encoder, so return it before touching the
	// guide lock. This also keeps the current program and its normal bumper
	// boundary intact while future programming is refreshed in the background.
	if session := globalTaterTVHLS.activeSessionForPlayer(player.ID, number); session != nil {
		session.touch()
		h.recordHLSPlayback(r, session, player, 0)
		return session, playerToken, true
	}
	baseURL := taterHTTPRequestBaseURL(r)
	guide, err := taterTVEnsureGuide(cfg, baseURL, time.Now())
	if err != nil {
		http.Error(w, "Failed to build TV lineup", http.StatusServiceUnavailable)
		return nil, "", false
	}
	channel, ok := taterTVFindChannel(guide.Channels, number)
	if !ok || channel.TotalDuration <= 0 || len(channel.Schedule) == 0 {
		http.Error(w, "Channel not found", http.StatusNotFound)
		return nil, "", false
	}

	ffmpegPath := effectiveFFmpegPath(cfg.Transcoding.FFmpegPath)
	if _, err := exec.LookPath(ffmpegPath); err != nil {
		slog.ErrorContext(r.Context(), "FFmpeg not available for Tube TV HLS", "path", ffmpegPath, "error", err)
		http.Error(w, "Transcoding unavailable: ffmpeg not found", http.StatusServiceUnavailable)
		return nil, "", false
	}

	profileID, profile := taterTVRequestedTranscodeProfile(cfg, r)
	requestedCodec := requestedTranscodeCodec(r)
	requestedAccel := h.requestedHLSAccel(cfg, r)
	clientLogoOverlay := taterTVClientLogoOverlayRequested(r)
	hdrFormats := taterTVRequestedHDRFormats(r)
	audioChannels := taterTVRequestedHLSAudioChannels(r)
	outputVideoRange := taterTVRequestedOutputVideoRange(r)
	outputFrameRate := taterTVRequestedOutputFrameRate(r)
	transcoder := &StreamHandler{configGetter: h.configGetter, streamTracker: h.streamTracker}
	accel, selectedHardwareDevice, videoCodecPreference := transcoder.selectTranscodeAccelerationAndCodec(r.Context(), ffmpegPath, cfg.Transcoding, profile, requestedAccel, requestedCodec)
	if requestedCodec == transcodeCodecHEVC && videoCodecPreference != transcodeCodecHEVC {
		if fallbackID, fallbackProfile, ok := requestedFallbackTranscodeProfile(r); ok {
			profileID = fallbackID
			profile = fallbackProfile
			accel, selectedHardwareDevice = transcoder.selectTranscodeAcceleration(r.Context(), ffmpegPath, cfg.Transcoding, profile, requestedAccel)
		}
	}
	if outputVideoRange == "hdr10" && normalizeTranscodeCodec(videoCodecPreference) != transcodeCodecHEVC {
		// A hardware or codec fallback must never label an 8-bit AVC stream as
		// HDR10. Keep the new session stable, but safely normalize it to SDR.
		outputVideoRange = "sdr"
	}
	if outputVideoRange == "hdr10" && !taterTVFFmpegHasFilter(r.Context(), ffmpegPath, "zscale") {
		// A mixed channel will eventually contain SDR artwork, commercials, or
		// bumpers. If this FFmpeg cannot place those pictures safely inside an
		// HDR10 signal, choose one reliable SDR session up front rather than fail
		// later at an item boundary.
		slog.WarnContext(r.Context(), "Tube TV HDR10 normalization unavailable; using fixed SDR output",
			"channel", channel.Number,
			"ffmpeg", ffmpegPath)
		outputVideoRange = "sdr"
	}
	transcodeCfg := cfg.Transcoding
	if selectedHardwareDevice != "" {
		transcodeCfg.HardwareDevice = selectedHardwareDevice
	}

	publicID := taterTVHLSPublicID(r, guide.StartedAt)
	key := taterTVHLSKey(
		channel.Number, publicID, profileID, requestedAccel, videoCodecPreference,
		clientLogoOverlay, hdrFormats, audioChannels, outputVideoRange, outputFrameRate,
	)
	// A Tube TV playlist becomes this player's active playback owner. Clear any
	// stale file conversion immediately, but retain a shared channel encoder when
	// another paired player is still watching it.
	stopTaterFilePlaybackForPlayer(player.ID, taterPlayerDisplayName(player), h.streamTracker)
	session := globalTaterTVHLS.get(key)
	if session != nil {
		if session.finished() {
			globalTaterTVHLS.removeIfSame(key, session)
		}
	}
	if !globalTaterTVHLS.bindPlayer(player.ID, key) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Tube TV playback has stopped", http.StatusGone)
		return nil, "", false
	}

	session = globalTaterTVHLS.get(key)
	if session != nil {
		session.touch()
		h.recordHLSPlayback(r, session, player, 0)
		return session, playerToken, true
	}

	// Give each encoder generation its own directory. A finished session may be
	// replaced under the same logical key while its asynchronous cleanup is
	// still completing; unique roots prevent the old cleanup from touching the
	// replacement session.
	sessionRoot := filepath.Join(
		taterTVHLSRoot(cfg),
		taterTVSafeName(key, "channel")+"-"+strconv.FormatInt(time.Now().UnixNano(), 10),
	)
	ctx, cancel := context.WithCancel(context.Background())
	videoCodec, _ := transcodeVideoSettingsForCodec(accel, transcodeCfg.HardwareDevice, profile, videoCodecPreference)
	effectiveAccel := effectiveTranscodeHardwareAccel(videoCodec)
	hardwareDevice := effectiveTranscodeHardwareDevice(effectiveAccel, transcodeCfg.HardwareDevice)
	session = &taterTVHLSSession{
		key:               key,
		publicID:          publicID,
		number:            channel.Number,
		profileID:         profileID,
		requestedAccel:    requestedAccel,
		ffmpegPath:        ffmpegPath,
		cfg:               cfg,
		transcodeCfg:      transcodeCfg,
		profile:           profile,
		accel:             accel,
		preferredCodec:    videoCodecPreference,
		effectiveAccel:    effectiveAccel,
		hardwareDevice:    hardwareDevice,
		videoCodec:        videoCodec,
		audioChannels:     audioChannels,
		clientLogoOverlay: clientLogoOverlay,
		hdrFormats:        hdrFormats,
		outputVideoRange:  outputVideoRange,
		outputFrameRate:   outputFrameRate,
		channel:           channel,
		guideStartedAt:    guide.StartedAt,
		sessionStartedAt:  time.Now(),
		root:              sessionRoot,
		cancel:            cancel,
		runDone:           make(chan struct{}),
		seen:              map[string]bool{},
		accessed:          time.Now(),
	}
	session, created := globalTaterTVHLS.addOrGet(key, session)
	if created {
		go session.run(ctx)
	}
	h.recordHLSPlayback(r, session, player, 0)
	return session, playerToken, true
}

func (h *TaterTVStreamHandler) authorizeTaterTVRequest(w http.ResponseWriter, r *http.Request) (*config.Config, string, *config.PlayerConfig, bool) {
	if h.configGetter == nil {
		http.Error(w, "Configuration unavailable", http.StatusServiceUnavailable)
		return nil, "", nil, false
	}
	cfg := h.configGetter()
	if cfg == nil {
		http.Error(w, "Configuration unavailable", http.StatusServiceUnavailable)
		return nil, "", nil, false
	}
	token := strings.TrimSpace(r.URL.Query().Get("player_token"))
	if token == "" {
		token = bearerToken(r.Header.Get("Authorization"))
	}
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Tater-Player-Token"))
	}
	player, ok := findTaterPlayerByToken(cfg, token)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Tater TV Channel"`)
		http.Error(w, "Unauthorized: valid player_token required", http.StatusUnauthorized)
		return nil, "", nil, false
	}
	return cfg, token, player, true
}

func (h *TaterTVStreamHandler) recordHLSPlayback(r *http.Request, session *taterTVHLSSession, player *config.PlayerConfig, bytesSent int64) {
	if h.streamTracker == nil || session == nil || player == nil {
		return
	}
	now := time.Now()
	startedAt := session.sessionStartedAt
	if startedAt.IsZero() {
		startedAt = now
	}
	position := 0.0
	if session.channel.TotalDuration > 0 && !session.guideStartedAt.IsZero() {
		elapsed := now.Sub(session.guideStartedAt).Seconds()
		if elapsed > 0 {
			position = math.Mod(elapsed, session.channel.TotalDuration)
		}
	}
	if position < 0 || math.IsNaN(position) || math.IsInf(position, 0) {
		position = 0
	}
	record := nzbfilesystem.ActiveStream{
		ID:               "tube-tv-" + session.key + "-" + player.ID,
		FilePath:         "Tube TV CH " + session.channel.Number + " - " + session.channel.Title,
		StartedAt:        startedAt,
		LastActivity:     now,
		Source:           "Tube TV",
		PlayerID:         player.ID,
		UserName:         taterPlayerDisplayName(player),
		ClientIP:         r.RemoteAddr,
		UserAgent:        r.UserAgent(),
		BytesSent:        bytesSent,
		Status:           "Streaming",
		PlaybackPosition: position,
		MediaDuration:    session.channel.TotalDuration,
		Transcoded:       true,
		TranscodeProfile: session.profileID,
		TranscodeName:    session.profile.Name,
		HardwareAccel:    session.effectiveAccel,
		HardwareDevice:   session.hardwareDevice,
		VideoCodec:       session.videoCodec,
		VideoMode:        "transcode",
		AudioMode:        "transcode",
		AudioCodec:       "aac",
		AudioChannels:    session.audioChannels,
		OutputWidth:      session.profile.MaxWidth,
		OutputHeight:     session.profile.MaxHeight,
		OutputVideoRange: session.outputVideoRange,
		HardwareActive:   session.effectiveAccel != "" && session.effectiveAccel != "none",
	}
	if i, offset, _ := taterTVCurrentSchedulePosition(session.channel, session.guideStartedAt, now); i >= 0 {
		row := session.channel.Schedule[i]
		dashboardProgram(row).apply(&record)
		// The channel clock includes earlier shows and commercial breaks.
		// A preview and its progress bar belong to the current file.
		if record.MediaPath != "" {
			record.PlaybackPosition = offset
			record.MediaDuration = rowFloat(row, "fullDuration")
			if record.MediaDuration <= 0 {
				record.MediaDuration = rowFloat(row, "mediaOffset") + rowFloat(row, "duration")
			}
		}
	}
	h.streamTracker.RecordPlayback(record)
}

func (h *TaterTVStreamHandler) requestedHLSAccel(cfg *config.Config, r *http.Request) string {
	requested := strings.TrimSpace(r.URL.Query().Get("hwaccel"))
	if requested == "" && cfg != nil {
		requested = cfg.Transcoding.HardwareAcceleration
	}
	if requested == "" {
		requested = "none"
	}
	return strings.ToLower(requested)
}

func (m *taterTVHLSManager) get(key string) *taterTVHLSSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	session := m.sessions[key]
	return session
}

// activeSessionForPlayer returns the stable encoder already owned by this
// player when it is still tuned to the requested channel. In particular, this
// lookup does not consult or lock the guide: an in-progress guide refresh must
// never interrupt playback that has already been planned.
func (m *taterTVHLSManager) activeSessionForPlayer(playerID, channelNumber string) *taterTVHLSSession {
	playerID = strings.TrimSpace(playerID)
	channelNumber = strings.TrimSpace(channelNumber)
	if playerID == "" || channelNumber == "" {
		return nil
	}

	m.mu.Lock()
	key := m.playerSessions[playerID]
	session := m.sessions[key]
	m.mu.Unlock()
	if session == nil || session.number != channelNumber || session.finished() {
		return nil
	}
	return session
}

func (m *taterTVHLSManager) addOrGet(key string, session *taterTVHLSSession) (*taterTVHLSSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked()
	if existing := m.sessions[key]; existing != nil {
		return existing, false
	}
	m.sessions[key] = session
	return session, true
}

func (m *taterTVHLSManager) removeIfSame(key string, session *taterTVHLSSession) {
	m.mu.Lock()
	if existing := m.sessions[key]; existing == session {
		delete(m.sessions, key)
		m.removeBindingsLocked(key)
		m.mu.Unlock()
		session.stop()
		return
	}
	m.mu.Unlock()
}

// bindPlayer assigns one Tube TV session to a paired player. When that player
// changes channels, the previous encoder is stopped immediately unless another
// player is still sharing it.
func (m *taterTVHLSManager) bindPlayer(playerID, key string) bool {
	playerID = strings.TrimSpace(playerID)
	key = strings.TrimSpace(key)
	if playerID == "" || key == "" {
		return false
	}

	var stopped *taterTVHLSSession
	m.mu.Lock()
	m.pruneStoppedPlayersLocked(time.Now())
	if _, explicitlyStopped := m.stoppedPlayers[strings.ToLower(playerID)]; explicitlyStopped {
		m.mu.Unlock()
		return false
	}
	if m.playerSessions == nil {
		m.playerSessions = map[string]string{}
	}
	oldKey := m.playerSessions[playerID]
	if oldKey == key {
		m.mu.Unlock()
		return true
	}
	m.playerSessions[playerID] = key
	if oldKey != "" && !m.keyInUseLocked(oldKey) {
		stopped = m.sessions[oldKey]
		delete(m.sessions, oldKey)
	}
	m.mu.Unlock()
	if stopped != nil {
		stopped.stop()
	}
	return true
}

func (m *taterTVHLSManager) unbindPlayer(playerID string) bool {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return false
	}

	var stopped *taterTVHLSSession
	m.mu.Lock()
	if m.stoppedPlayers == nil {
		m.stoppedPlayers = map[string]time.Time{}
	}
	m.stoppedPlayers[strings.ToLower(playerID)] = time.Now()
	oldKey := m.playerSessions[playerID]
	delete(m.playerSessions, playerID)
	if oldKey != "" && !m.keyInUseLocked(oldKey) {
		stopped = m.sessions[oldKey]
		delete(m.sessions, oldKey)
	}
	m.mu.Unlock()
	if stopped != nil {
		stopped.stop()
	}
	return oldKey != ""
}

// allowPlayer clears an explicit-stop tombstone only when the player asks the
// playback-session endpoint for a deliberate new Tube TV plan.
func (m *taterTVHLSManager) allowPlayer(playerID string) {
	playerID = strings.ToLower(strings.TrimSpace(playerID))
	if playerID == "" {
		return
	}
	m.mu.Lock()
	delete(m.stoppedPlayers, playerID)
	m.mu.Unlock()
}

func (m *taterTVHLSManager) playerRecentlyStopped(playerID string) bool {
	playerID = strings.ToLower(strings.TrimSpace(playerID))
	if playerID == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneStoppedPlayersLocked(time.Now())
	_, stopped := m.stoppedPlayers[playerID]
	return stopped
}

func (m *taterTVHLSManager) playerBoundTo(playerID, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.TrimSpace(key) != "" && m.playerSessions[strings.TrimSpace(playerID)] == strings.TrimSpace(key)
}

func (m *taterTVHLSManager) keyInUseLocked(key string) bool {
	for _, boundKey := range m.playerSessions {
		if boundKey == key {
			return true
		}
	}
	return false
}

func (m *taterTVHLSManager) removeBindingsLocked(key string) {
	for playerID, boundKey := range m.playerSessions {
		if boundKey == key {
			delete(m.playerSessions, playerID)
		}
	}
}

func (m *taterTVHLSManager) pruneLocked() {
	now := time.Now()
	m.pruneStoppedPlayersLocked(now)
	for key, session := range m.sessions {
		if now.Sub(session.lastAccessed()) > taterTVHLSIdleTimeout || session.finishedAndIdle(now) {
			session.stop()
			delete(m.sessions, key)
			m.removeBindingsLocked(key)
		}
	}
}

func (m *taterTVHLSManager) pruneStoppedPlayersLocked(now time.Time) {
	for playerID, stoppedAt := range m.stoppedPlayers {
		if now.Sub(stoppedAt) >= taterTVHLSStoppedPlayerTTL {
			delete(m.stoppedPlayers, playerID)
		}
	}
}

func (s *taterTVHLSSession) run(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.done = true
		s.mu.Unlock()
		if s.runDone != nil {
			close(s.runDone)
		}
	}()
	_ = os.RemoveAll(s.root)
	if err := os.MkdirAll(s.root, 0755); err != nil {
		s.setError(err)
		return
	}

	items, err := taterTVResolveStreamItems(s.cfg, s.channel, s.guideStartedAt, s.sessionStartedAt, taterTVHLSRunWindow.Seconds())
	if err != nil {
		s.setError(err)
		return
	}
	if len(items) == 0 {
		s.setError(fmt.Errorf("no channel items"))
		return
	}
	logoFile := ""
	if !s.clientLogoOverlay && taterTVChannelLogoEnabled(s.cfg, s.channel) && s.channel.LogoPath != "" {
		if resolvedLogo, err := taterTVResolveLogoFile(ctx, s.cfg, s.channel.LogoPath); err == nil {
			logoFile = resolvedLogo
		} else {
			slog.WarnContext(ctx, "Tube TV HLS logo unavailable", "channel", s.number, "logo_path", s.channel.LogoPath, "error", err)
		}
	}

	if err := s.transcodeProgramSegments(ctx, items, logoFile); err != nil {
		s.setError(err)
		slog.WarnContext(ctx, "Tube TV HLS segmenter failed",
			"channel", s.number,
			"items", len(items),
			"error", err)
	}
}

func (s *taterTVHLSSession) transcodeProgramSegments(ctx context.Context, items []taterTVStreamItem, logoFile string) error {
	played := 0
	failed := 0
	for index, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		itemDirRel := fmt.Sprintf("item-%05d", index)
		itemDir := filepath.Join(s.root, itemDirRel)
		if err := os.MkdirAll(itemDir, 0755); err != nil {
			return err
		}
		playlistPath := filepath.Join(itemDir, "index.m3u8")
		segmentExtension := ".ts"
		if normalizeTranscodeCodec(s.preferredCodec) == transcodeCodecHEVC {
			segmentExtension = ".m4s"
		}
		segmentPattern := filepath.Join(itemDir, "seg-%05d"+segmentExtension)
		sourceRange, outputRange, toneMapFilter, rangeErr := s.itemVideoRangePlan(ctx, item)
		if rangeErr != nil {
			failed++
			slog.WarnContext(ctx, "Tube TV HLS item range conversion unavailable; skipping",
				"channel", s.number,
				"index", index,
				"title", item.Title,
				"kind", item.Kind,
				"error", rangeErr)
			continue
		}
		audioTrack := s.itemAudioTrack(ctx, item)
		// Every schedule item is encoded by a separate FFmpeg process. Keep the
		// MPEG-TS clock continuous across those processes; resetting it to zero at
		// an ad or bumper boundary can leave stricter TV players waiting forever
		// for timestamps that have already passed.
		timelineOffset := s.nextTimestampOffsetSeconds()
		args := buildTaterTVChannelHLSArgsWithTimelineRangeAndAudio(
			s.transcodeCfg, s.profile, s.accel, s.preferredCodec,
			item.Path, item.StartSeconds, item.DurationSeconds,
			timelineOffset, taterTVLogoForItem(item, logoFile),
			s.channel.LogoPosition, playlistPath, segmentPattern,
			sourceRange, outputRange, toneMapFilter, audioTrack, s.audioChannels,
			s.outputFrameRate,
		)
		var stderr limitedBuffer
		cmd := exec.CommandContext(ctx, s.ffmpegPath, args...)
		cmd.Stderr = &stderr

		beforeSegments := s.segmentCount()
		slog.InfoContext(ctx, "Starting Tube TV HLS item transcode",
			"channel", s.number,
			"index", index,
			"items", len(items),
			"title", item.Title,
			"kind", item.Kind,
			"path", item.Path,
			"start_seconds", item.StartSeconds,
			"duration_seconds", item.DurationSeconds,
			"timeline_offset", timelineOffset,
			"profile", s.profileID,
			"hardware_acceleration", s.accel,
			"video_codec", s.videoCodec,
			"audio_codec", "aac",
			"audio_track", audioTrack,
			"audio_channels", s.audioChannels,
			"output_frame_rate", s.outputFrameRate,
			"source_video_range", sourceRange,
			"output_video_range", outputRange)

		if err := cmd.Start(); err != nil {
			failed++
			slog.WarnContext(ctx, "Tube TV HLS item failed to start",
				"channel", s.number,
				"index", index,
				"title", item.Title,
				"kind", item.Kind,
				"error", err)
			continue
		}

		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		err := s.monitorHLSItem(ctx, cmd, done, itemDirRel, playlistPath, item)
		afterSegments := s.segmentCount()
		if afterSegments > beforeSegments {
			played++
		}
		if errors.Is(err, errTaterTVHLSIdle) {
			slog.InfoContext(ctx, "Stopping idle Tube TV HLS session",
				"channel", s.number,
				"index", index,
				"segments", afterSegments)
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			slog.WarnContext(ctx, "Tube TV HLS item failed; skipping",
				"channel", s.number,
				"index", index,
				"title", item.Title,
				"kind", item.Kind,
				"segments_before", beforeSegments,
				"segments_after", afterSegments,
				"error", err,
				"stderr", stderr.String())
			continue
		}
		if afterSegments <= beforeSegments {
			failed++
			slog.WarnContext(ctx, "Tube TV HLS item produced no segments; skipping",
				"channel", s.number,
				"index", index,
				"title", item.Title,
				"kind", item.Kind)
		}
	}
	if played == 0 {
		return fmt.Errorf("no Tube TV HLS items produced segments; failures=%d", failed)
	}
	return nil
}

func (s *taterTVHLSSession) itemAudioTrack(ctx context.Context, item taterTVStreamItem) int {
	info, err := probeTaterPlaybackMediaCached(ctx, s.cfg, item.Path)
	if err != nil {
		return 0
	}
	selected := selectTaterPlaybackAudioTrack(&info, nil, nil)
	if selected < 0 {
		return 0
	}
	return selected
}

func (s *taterTVHLSSession) itemVideoRangePlan(ctx context.Context, item taterTVStreamItem) (string, string, string, error) {
	info, err := probeTaterPlaybackMediaCached(ctx, s.cfg, item.Path)
	if err != nil {
		info = taterPlaybackMediaInfoFromReleaseName(item.Path)
	}
	sourceRange := cleanTaterVideoRange(info.VideoRange)
	if sourceRange == "" {
		sourceRange = "sdr"
	}
	if targetRange := cleanTaterVideoRange(s.outputVideoRange); targetRange != "" {
		return s.fixedItemVideoRangePlan(ctx, info, sourceRange, targetRange)
	}
	outputRange := "sdr"
	toneMapped := sourceRange != "sdr"
	if normalizeTranscodeCodec(s.preferredCodec) == transcodeCodecHEVC {
		outputRange, toneMapped = taterTVPlaybackOutputRange(info, s.hdrFormats)
	}
	if !toneMapped {
		return sourceRange, outputRange, "", nil
	}
	implementation := taterToneMapFilterForFFmpeg(ctx, s.ffmpegPath, sourceRange)
	if implementation == "" {
		return sourceRange, "sdr", "", fmt.Errorf("tone mapping is unavailable for %s", sourceRange)
	}
	return sourceRange, "sdr", implementation, nil
}

func (s *taterTVHLSSession) fixedItemVideoRangePlan(
	ctx context.Context,
	info taterPlaybackMediaInfo,
	sourceRange, targetRange string,
) (string, string, string, error) {
	if targetRange == "sdr" {
		if sourceRange == "sdr" {
			return sourceRange, targetRange, "", nil
		}
		implementation := taterToneMapFilterForFFmpeg(ctx, s.ffmpegPath, sourceRange)
		if implementation == "" {
			return sourceRange, targetRange, "", fmt.Errorf("tone mapping is unavailable for %s", sourceRange)
		}
		return sourceRange, targetRange, implementation, nil
	}

	if targetRange != "hdr10" {
		return sourceRange, "sdr", "", fmt.Errorf("unsupported fixed Tube TV range %s", targetRange)
	}

	switch sourceRange {
	case "hdr10", "hdr10plus":
		return sourceRange, targetRange, "", nil
	case "dolby_vision":
		if info.DolbyVisionProfile == 7 ||
			(info.DolbyVisionProfile == 8 && info.DolbyVisionCompatibilityID == 1) {
			return sourceRange, targetRange, "", nil
		}
	}

	if !taterTVFFmpegHasFilter(ctx, s.ffmpegPath, "zscale") {
		return sourceRange, targetRange, "", fmt.Errorf("HDR10 normalization requires FFmpeg zscale")
	}
	switch sourceRange {
	case "sdr":
		return sourceRange, targetRange, "sdr_to_hdr10_zscale", nil
	case "hlg":
		return sourceRange, targetRange, "hlg_to_hdr10_zscale", nil
	case "dolby_vision":
		if info.DolbyVisionProfile == 8 && info.DolbyVisionCompatibilityID == 4 {
			return sourceRange, targetRange, "hlg_to_hdr10_zscale", nil
		}
		implementation := taterToneMapFilterForFFmpeg(ctx, s.ffmpegPath, sourceRange)
		if implementation == "" {
			return sourceRange, targetRange, "", fmt.Errorf("Dolby Vision normalization requires tone mapping support")
		}
		return sourceRange, targetRange, implementation + "_to_hdr10_zscale", nil
	default:
		return sourceRange, targetRange, "sdr_to_hdr10_zscale", nil
	}
}

func taterTVFFmpegHasFilter(parent context.Context, ffmpegPath, filterName string) bool {
	ffmpegPath = strings.TrimSpace(ffmpegPath)
	filterName = strings.ToLower(strings.TrimSpace(filterName))
	if ffmpegPath == "" || filterName == "" {
		return false
	}
	key := ffmpegPath + "|" + filterName
	if cached, ok := taterTVFFmpegFilterCache.Load(key); ok {
		return cached.(bool)
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-filters").CombinedOutput()
	found := err == nil && strings.Contains(strings.ToLower(string(out)), " "+filterName+" ")
	taterTVFFmpegFilterCache.Store(key, found)
	return found
}

func (s *taterTVHLSSession) monitorHLSItem(ctx context.Context, cmd *exec.Cmd, done <-chan error, itemDirRel, playlistPath string, item taterTVStreamItem) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			s.appendItemSegments(itemDirRel, playlistPath, item)
			return err
		case <-ticker.C:
			s.appendItemSegments(itemDirRel, playlistPath, item)
			if time.Since(s.lastAccessed()) > taterTVHLSIdleTimeout {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
				<-done
				return errTaterTVHLSIdle
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *taterTVHLSSession) appendItemSegments(itemDirRel, playlistPath string, item taterTVStreamItem) {
	segments, err := parseTaterTVHLSPlaylist(playlistPath)
	if err != nil {
		return
	}
	itemAlreadyAppended := false
	s.mu.Lock()
	for relPath := range s.seen {
		if strings.HasPrefix(relPath, itemDirRel+"/") {
			itemAlreadyAppended = true
			break
		}
	}
	s.mu.Unlock()
	for _, segment := range segments {
		relPath := filepath.ToSlash(filepath.Join(itemDirRel, segment.File))
		s.mu.Lock()
		alreadySeen := s.seen[relPath]
		s.mu.Unlock()
		if alreadySeen {
			continue
		}
		absPath := filepath.Join(s.root, filepath.FromSlash(relPath))
		if stat, err := os.Stat(absPath); err != nil || stat.IsDir() || stat.Size() == 0 {
			continue
		}
		initPath := ""
		if segment.InitFile != "" {
			initPath = filepath.ToSlash(filepath.Join(itemDirRel, segment.InitFile))
			absInitPath := filepath.Join(s.root, filepath.FromSlash(initPath))
			if stat, err := os.Stat(absInitPath); err != nil || stat.IsDir() || stat.Size() == 0 {
				continue
			}
		}
		s.mu.Lock()
		if s.seen[relPath] {
			s.mu.Unlock()
			continue
		}
		sequence := int64(len(s.segments))
		s.seen[relPath] = true
		s.segments = append(s.segments, taterTVHLSSegment{
			Sequence:      sequence,
			Duration:      segment.Duration,
			Path:          relPath,
			InitPath:      initPath,
			Discontinuity: !itemAlreadyAppended && sequence > 0,
			Title:         item.Title,
			Kind:          item.Kind,
		})
		s.mu.Unlock()
		itemAlreadyAppended = true
	}
	s.pruneSegmentFiles()
}

func (s *taterTVHLSSession) segmentURI(relPath, playerToken string) string {
	u := "/api/tater/tv/channel/" + url.PathEscape(s.number) + "/hls/" + url.PathEscape(s.publicID)
	for _, part := range strings.Split(filepath.ToSlash(relPath), "/") {
		u += "/" + url.PathEscape(part)
	}
	q := url.Values{}
	q.Set("player_token", playerToken)
	q.Set("profile", s.profileID)
	q.Set("hwaccel", s.requestedAccel)
	q.Set("codec", normalizeTranscodeCodec(s.preferredCodec))
	q.Set("tater_audio_channels", strconv.Itoa(s.audioChannels))
	if s.clientLogoOverlay {
		q.Set("tater_client_logo_overlay", "1")
	}
	if len(s.hdrFormats) > 0 {
		q.Set("tater_hdr_formats", strings.Join(s.hdrFormats, ","))
	}
	if s.outputVideoRange != "" {
		q.Set("tater_tv_output_range", s.outputVideoRange)
	}
	if s.outputFrameRate != "" {
		q.Set("tater_tv_output_fps", s.outputFrameRate)
	}
	return u + "?" + q.Encode()
}

func (s *taterTVHLSSession) playlist(playerToken string) string {
	s.touch()
	s.mu.Lock()
	defer s.mu.Unlock()

	start := 0
	if len(s.segments) > taterTVHLSPlaylistLimit {
		start = len(s.segments) - taterTVHLSPlaylistLimit
	}
	discontinuitySequence := 0
	for _, segment := range s.segments[:start] {
		if segment.Discontinuity {
			discontinuitySequence++
		}
	}
	segments := append([]taterTVHLSSegment(nil), s.segments[start:]...)
	target := taterTVHLSSegmentSeconds
	for _, segment := range segments {
		if int(math.Ceil(segment.Duration)) > target {
			target = int(math.Ceil(segment.Duration))
		}
	}
	sequence := int64(0)
	if len(segments) > 0 {
		sequence = segments[0].Sequence
	}
	var builder strings.Builder
	builder.WriteString("#EXTM3U\n")
	version := 3
	for _, segment := range segments {
		if segment.InitPath != "" {
			version = 7
			break
		}
	}
	builder.WriteString("#EXT-X-VERSION:" + strconv.Itoa(version) + "\n")
	builder.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	builder.WriteString("#EXT-X-TARGETDURATION:" + strconv.Itoa(target) + "\n")
	builder.WriteString("#EXT-X-MEDIA-SEQUENCE:" + strconv.FormatInt(sequence, 10) + "\n")
	if discontinuitySequence > 0 {
		builder.WriteString("#EXT-X-DISCONTINUITY-SEQUENCE:" + strconv.Itoa(discontinuitySequence) + "\n")
	}
	if len(segments) > taterTVHLSLiveStartSegments {
		startOffset := -float64(taterTVHLSSegmentSeconds * taterTVHLSLiveStartSegments)
		builder.WriteString("#EXT-X-START:TIME-OFFSET=" + strconv.FormatFloat(startOffset, 'f', 3, 64) + ",PRECISE=YES\n")
	}
	currentInitPath := ""
	for _, segment := range segments {
		if segment.Discontinuity {
			builder.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if segment.InitPath != "" && segment.InitPath != currentInitPath {
			builder.WriteString("#EXT-X-MAP:URI=\"")
			builder.WriteString(s.segmentURI(segment.InitPath, playerToken))
			builder.WriteString("\"\n")
			currentInitPath = segment.InitPath
		}
		builder.WriteString("#EXTINF:" + strconv.FormatFloat(segment.Duration, 'f', 3, 64) + ",\n")
		builder.WriteString(s.segmentURI(segment.Path, playerToken) + "\n")
	}
	if s.done {
		builder.WriteString("#EXT-X-ENDLIST\n")
	}
	if len(segments) == 0 && s.err != nil {
		builder.WriteString("#EXT-X-ENDLIST\n")
	}
	return builder.String()
}

func (s *taterTVHLSSession) segmentCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.segments)
}

func (s *taterTVHLSSession) nextTimestampOffsetSeconds() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0.0
	validSegments := 0
	discontinuities := 0
	for _, segment := range s.segments {
		if segment.Duration > 0 && !math.IsNaN(segment.Duration) && !math.IsInf(segment.Duration, 0) {
			total += segment.Duration
			validSegments++
		}
		if segment.Discontinuity {
			discontinuities++
		}
	}
	if validSegments > 0 {
		total += float64(discontinuities+1) * taterTVHLSTimestampGuardSeconds
	}
	return total
}

func (s *taterTVHLSSession) finished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

func (s *taterTVHLSSession) finishedAndIdle(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done && now.Sub(s.accessed) > time.Hour
}

func (s *taterTVHLSSession) lastAccessed() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accessed
}

func (s *taterTVHLSSession) touch() {
	s.mu.Lock()
	s.accessed = time.Now()
	s.mu.Unlock()
}

func (s *taterTVHLSSession) stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.cleanupAfterStop()
}

func (s *taterTVHLSSession) setError(err error) {
	s.mu.Lock()
	s.err = err
	s.done = true
	s.mu.Unlock()
}

func parseTaterTVHLSPlaylist(path string) ([]taterTVParsedHLSSegment, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	out := []taterTVParsedHLSSegment{}
	duration := 0.0
	initFile := ""
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXTINF:") {
			raw := strings.TrimPrefix(line, "#EXTINF:")
			raw = strings.TrimSuffix(raw, ",")
			duration, _ = strconv.ParseFloat(raw, 64)
			continue
		}
		if strings.HasPrefix(line, "#EXT-X-MAP:") {
			if parsed := taterHLSMapURI(line); parsed != "" {
				initFile = filepath.Base(parsed)
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasSuffix(line, ".tmp") {
			continue
		}
		out = append(out, taterTVParsedHLSSegment{Duration: duration, File: filepath.Base(line), InitFile: initFile})
		duration = 0
	}
	return out, scanner.Err()
}

func taterHLSMapURI(line string) string {
	const marker = `URI="`
	start := strings.Index(line, marker)
	if start < 0 {
		return ""
	}
	start += len(marker)
	end := strings.Index(line[start:], `"`)
	if end < 0 {
		return ""
	}
	return line[start : start+end]
}

func buildTaterTVChannelHLSArgs(cfg config.TranscodingConfig, profile transcodeProfile, accel string, inputPath string, startSeconds, durationSeconds float64, logoFile, logoPosition, outputPlaylist, segmentPattern string) []string {
	return buildTaterTVChannelHLSArgsWithCodec(cfg, profile, accel, transcodeCodecH264, inputPath, startSeconds, durationSeconds, logoFile, logoPosition, outputPlaylist, segmentPattern)
}

func buildTaterTVChannelHLSArgsWithCodec(cfg config.TranscodingConfig, profile transcodeProfile, accel, preferredCodec string, inputPath string, startSeconds, durationSeconds float64, logoFile, logoPosition, outputPlaylist, segmentPattern string) []string {
	return buildTaterTVChannelHLSArgsWithTimeline(
		cfg, profile, accel, preferredCodec, inputPath, startSeconds,
		durationSeconds, 0, logoFile, logoPosition, outputPlaylist, segmentPattern,
	)
}

func buildTaterTVChannelHLSArgsWithTimeline(cfg config.TranscodingConfig, profile transcodeProfile, accel, preferredCodec string, inputPath string, startSeconds, durationSeconds, timelineOffset float64, logoFile, logoPosition, outputPlaylist, segmentPattern string) []string {
	return buildTaterTVChannelHLSArgsWithTimelineAndRange(
		cfg, profile, accel, preferredCodec, inputPath, startSeconds,
		durationSeconds, timelineOffset, logoFile, logoPosition,
		outputPlaylist, segmentPattern, "sdr", "sdr", "",
	)
}

func buildTaterTVChannelHLSArgsWithTimelineAndRange(cfg config.TranscodingConfig, profile transcodeProfile, accel, preferredCodec string, inputPath string, startSeconds, durationSeconds, timelineOffset float64, logoFile, logoPosition, outputPlaylist, segmentPattern, sourceVideoRange, outputVideoRange, toneMapFilter string) []string {
	return buildTaterTVChannelHLSArgsWithTimelineRangeAndAudio(
		cfg, profile, accel, preferredCodec, inputPath, startSeconds,
		durationSeconds, timelineOffset, logoFile, logoPosition,
		outputPlaylist, segmentPattern, sourceVideoRange, outputVideoRange,
		toneMapFilter, 0, 2, "",
	)
}

func buildTaterTVChannelHLSArgsWithTimelineRangeAndAudio(cfg config.TranscodingConfig, profile transcodeProfile, accel, preferredCodec string, inputPath string, startSeconds, durationSeconds, timelineOffset float64, logoFile, logoPosition, outputPlaylist, segmentPattern, sourceVideoRange, outputVideoRange, toneMapFilter string, audioTrack, audioChannels int, outputFrameRate string) []string {
	audioChannels = normalizeTaterTVHLSAudioChannels(audioChannels)
	audioBitrate, audioChannels := taterAACTranscodeSettings(profile.AudioBitrate, audioChannels)
	args := []string{
		"-hide_banner",
		"-loglevel", "warning",
		"-nostdin",
	}
	args = append(args, transcodeHardwareInitArgs(cfg, accel)...)
	args = append(args,
		"-readrate", "1",
		// Apple requires at least six segments in a live playlist. Allow FFmpeg
		// to prepare that initial window without real-time input throttling, then
		// return to real-time pacing for the rest of the channel.
		"-readrate_initial_burst", strconv.Itoa(taterTVHLSInitialSegments*taterTVHLSSegmentSeconds),
	)
	if startSeconds > 0 {
		args = append(args, "-ss", strconv.FormatFloat(startSeconds, 'f', 3, 64))
	}
	args = append(args, "-i", inputPath)
	logoFile = strings.TrimSpace(logoFile)
	if logoFile != "" {
		args = append(args, "-loop", "1", "-framerate", "30", "-i", logoFile)
	}
	if durationSeconds > 0 {
		args = append(args, "-t", strconv.FormatFloat(durationSeconds, 'f', 3, 64))
	}
	// Tube TV deliberately stays on the portable Spline scaler. Channels are
	// continuous and may move between programs, commercials, and bumpers with
	// different resolutions; AI upscaling is reserved for on-demand playback.
	videoCodec, filters := transcodeVideoSettingsForCodecAndScaler(
		accel, cfg.HardwareDevice, profile, preferredCodec, "spline", 0, 0,
	)
	filters = appendTaterTVRangeConversionFilter(
		filters, sourceVideoRange, outputVideoRange, toneMapFilter,
	)
	if normalizeTranscodeCodec(preferredCodec) == transcodeCodecHEVC {
		filters = taterVideoFiltersForHEVCMain10(filters, videoCodec)
	}
	filters = taterTVHLSNormalizeFilters(filters, profile, outputFrameRate)
	if logoFile != "" {
		args = append(args,
			"-filter_complex", taterTVChannelLogoFilter(filters, profile, logoPosition),
			"-map", "[vout]",
			"-map", taterAudioMap(audioTrack, true),
			"-sn",
		)
	} else {
		args = append(args,
			"-map", "0:v:0",
			"-map", taterAudioMap(audioTrack, true),
			"-sn",
		)
		if filters != "" {
			args = append(args, "-vf", filters)
		}
	}
	args = append(args,
		"-af", "aresample=async=1:first_pts=0",
		"-c:v", videoCodec,
		"-b:v", profile.VideoBitrate,
		"-maxrate", profile.MaxRate,
		"-bufsize", profile.BufferSize,
	)
	args = appendVideoEncoderOptions(args, videoCodec, profile)
	if normalizeTranscodeCodec(preferredCodec) == transcodeCodecHEVC {
		args = appendHEVCMain10EncoderOptions(args, videoCodec, outputVideoRange)
	}
	args = append(args,
		"-flags:v", "+cgop",
		"-g", strconv.Itoa(taterTVHLSGOPSize(outputFrameRate)),
		"-bf", "0",
	)
	if outputFrameRate != "" {
		args = append(args, "-fps_mode", "cfr")
	}
	if videoCodec == "h264_qsv" || videoCodec == "hevc_qsv" {
		args = append(args, "-forced_idr", "1")
	}
	args = append(args,
		"-c:a", "aac",
		"-b:a", audioBitrate,
		"-ac", strconv.Itoa(audioChannels),
		"-ar", "48000",
		"-fflags", "+genpts",
		// Each schedule item is encoded independently, then placed on one
		// continuous MPEG-TS timeline with -output_ts_offset below. make_zero
		// cancels that offset inside the HLS MPEG-TS muxer and makes every ad or
		// bumper jump back to timestamp zero, which stalls stricter TV players.
		"-avoid_negative_ts", "disabled",
		"-force_key_frames", "expr:gte(t,n_forced*"+strconv.Itoa(taterTVHLSSegmentSeconds)+")",
		"-bsf:v", "dump_extra=freq=keyframe",
		"-muxdelay", "0",
		"-muxpreload", "0",
	)
	args = appendTaterVideoRangeOutputMetadata(args, outputVideoRange)
	if timelineOffset > 0 && !math.IsNaN(timelineOffset) && !math.IsInf(timelineOffset, 0) {
		args = append(args,
			"-output_ts_offset", strconv.FormatFloat(timelineOffset, 'f', 6, 64),
		)
	}
	args = append(args, "-f", "hls", "-hls_time", strconv.Itoa(taterTVHLSSegmentSeconds))
	if normalizeTranscodeCodec(preferredCodec) == transcodeCodecHEVC {
		segmentPattern = strings.TrimSuffix(segmentPattern, filepath.Ext(segmentPattern)) + ".m4s"
		args = append(args,
			"-tag:v", "hvc1",
			"-hls_segment_type", "fmp4",
			"-hls_fmp4_init_filename", "init.mp4",
		)
	} else {
		args = append(args,
			"-hls_segment_type", "mpegts",
			"-hls_segment_options", "mpegts_flags=+resend_headers+initial_discontinuity:mpegts_copyts=1",
		)
	}
	args = append(args,
		"-hls_flags", "independent_segments+temp_file",
		"-hls_list_size", "0",
		"-hls_segment_filename", segmentPattern,
		outputPlaylist,
	)
	return args
}

func appendTaterTVRangeConversionFilter(filters, sourceRange, targetRange, implementation string) string {
	sourceRange = cleanTaterVideoRange(sourceRange)
	targetRange = cleanTaterVideoRange(targetRange)
	implementation = strings.ToLower(strings.TrimSpace(implementation))
	if targetRange == "sdr" {
		return appendTaterToneMapFilter(filters, sourceRange, targetRange, implementation)
	}
	if targetRange != "hdr10" || implementation == "" {
		return filters
	}

	// SDR material remains visually SDR (nominal 100-nit white), but is encoded
	// inside the fixed BT.2020/PQ Tube TV signal. This keeps the television in
	// HDR10 mode without stretching SDR contrast or changing HDMI modes.
	sdrToHDR10 := "zscale=pin=bt709:tin=bt709:min=bt709:rin=tv:" +
		"p=bt2020:t=linear:m=bt2020nc:r=tv:npl=100," +
		"format=gbrpf32le,zscale=p=bt2020:t=smpte2084:m=bt2020nc:r=tv:npl=100," +
		"format=yuv420p10le"
	hlgToHDR10 := "zscale=pin=bt2020:tin=arib-std-b67:min=bt2020nc:rin=tv:" +
		"p=bt2020:t=linear:m=bt2020nc:r=tv:npl=1000," +
		"format=gbrpf32le,zscale=p=bt2020:t=smpte2084:m=bt2020nc:r=tv:npl=1000," +
		"format=yuv420p10le"

	conversion := ""
	switch implementation {
	case "sdr_to_hdr10_zscale":
		conversion = sdrToHDR10
	case "hlg_to_hdr10_zscale":
		conversion = hlgToHDR10
	case "tonemapx_to_hdr10_zscale", "zscale_to_hdr10_zscale":
		// Profile-5 or otherwise non-compatible Dolby Vision is first reduced to
		// a safe SDR picture, then placed in the session's fixed HDR10 container.
		toneMapImplementation := strings.TrimSuffix(implementation, "_to_hdr10_zscale")
		conversion = appendTaterToneMapFilter("", sourceRange, "sdr", toneMapImplementation)
		if conversion != "" {
			conversion += "," + sdrToHDR10
		}
	}
	if conversion == "" {
		return filters
	}
	if strings.TrimSpace(filters) == "" {
		return conversion
	}
	return conversion + "," + filters
}

func taterTVHLSNormalizeFilters(filters string, profile transcodeProfile, outputFrameRate string) string {
	preFilters, postFilters := splitTaterTVOverlayFilters(filters)
	normalize := fmt.Sprintf(
		"pad=w=%d:h=%d:x=(ow-iw)/2:y=(oh-ih)/2:color=black,setsar=1",
		profile.MaxWidth,
		profile.MaxHeight,
	)
	if outputFrameRate != "" {
		// Capability-v6 Apple clients request a single channel cadence. Repeating
		// frames here is deliberate: it avoids an HDMI refresh-rate switch at each
		// program, commercial, or bumper boundary.
		normalize += ",fps=" + outputFrameRate
	}
	if strings.TrimSpace(preFilters) == "" {
		preFilters = normalize
	} else {
		preFilters += "," + normalize
	}
	return preFilters + postFilters
}

func taterTVHLSGOPSize(outputFrameRate string) int {
	rate, err := strconv.ParseFloat(strings.TrimSpace(outputFrameRate), 64)
	if strings.Contains(outputFrameRate, "/") {
		parts := strings.SplitN(outputFrameRate, "/", 2)
		numerator, numeratorErr := strconv.ParseFloat(parts[0], 64)
		denominator, denominatorErr := strconv.ParseFloat(parts[1], 64)
		if numeratorErr == nil && denominatorErr == nil && denominator > 0 {
			rate, err = numerator/denominator, nil
		}
	}
	if err != nil || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 60
	}
	return max(1, int(math.Round(rate*float64(taterTVHLSSegmentSeconds))))
}

func taterTVHLSRoot(cfg *config.Config) string {
	root := ""
	if cfg != nil {
		root = strings.TrimSpace(cfg.Metadata.RootPath)
	}
	if root == "" {
		root = "/config/metadata"
	}
	return filepath.Join(root, "tube-tv-hls")
}

func taterTVHLSRequestMatchesCurrentBoot(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return true
	}
	session := strings.TrimSpace(r.URL.Query().Get("tv_session"))
	// Continue accepting legacy player URLs that predate process generations.
	// Current players always receive a generation-tagged playback plan.
	return session == "" || session == taterTVHLSBootID
}

func annotateTaterTVHLSSession(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	query := parsed.Query()
	query.Set("tv_session", taterTVHLSBootID)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func taterTVHLSPublicID(r *http.Request, guideStartedAt time.Time) string {
	session := strings.TrimSpace(r.URL.Query().Get("tv_session"))
	if session == "" && !guideStartedAt.IsZero() {
		session = strconv.FormatInt(guideStartedAt.Unix(), 10)
	}
	if session == "" {
		session = "live"
	}
	return taterTVSafeName(session, "live")
}

func taterTVHLSKey(number, sessionID, profileID, requestedAccel, preferredCodec string, clientLogoOverlay bool, hdrFormats []string, audioChannels int, outputVideoRange, outputFrameRate string) string {
	logoMode := "server-logo"
	if clientLogoOverlay {
		logoMode = "client-logo"
	}
	raw := strings.Join([]string{
		number, sessionID, profileID, requestedAccel,
		normalizeTranscodeCodec(preferredCodec), logoMode,
		strings.Join(normalizeTaterTVHDRFormats(hdrFormats), ","),
		strconv.Itoa(normalizeTaterTVHLSAudioChannels(audioChannels)),
		taterTVNormalizeRequestedOutputVideoRange(outputVideoRange),
		taterTVNormalizeRequestedOutputFrameRate(outputFrameRate),
	}, "|")
	sum := sha1.Sum([]byte(raw))
	return number + "-" + hex.EncodeToString(sum[:])[:16]
}

func taterTVRequestedHLSAudioChannels(r *http.Request) int {
	return normalizeTaterTVHLSAudioChannels(requestedTaterAudioChannels(r))
}

func normalizeTaterTVHLSAudioChannels(channels int) int {
	if channels == 6 {
		return 6
	}
	return 2
}

func taterTVRequestedHDRFormats(r *http.Request) []string {
	if r == nil || r.URL == nil {
		return nil
	}
	return normalizeTaterTVHDRFormats(strings.Split(r.URL.Query().Get("tater_hdr_formats"), ","))
}

func taterTVRequestedOutputVideoRange(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	return taterTVNormalizeRequestedOutputVideoRange(r.URL.Query().Get("tater_tv_output_range"))
}

func taterTVNormalizeRequestedOutputVideoRange(value string) string {
	value = cleanTaterVideoRange(value)
	if value == "sdr" || value == "hdr10" {
		return value
	}
	return ""
}

func taterTVRequestedOutputFrameRate(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	return taterTVNormalizeRequestedOutputFrameRate(r.URL.Query().Get("tater_tv_output_fps"))
}

func taterTVNormalizeRequestedOutputFrameRate(value string) string {
	value = strings.TrimSpace(value)
	switch value {
	case "60000/1001", "50", "30000/1001", "24000/1001":
		return value
	default:
		return ""
	}
}

func normalizeTaterTVHDRFormats(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		format := cleanTaterVideoRange(value)
		if format == "" || format == "sdr" || seen[format] {
			continue
		}
		seen[format] = true
		out = append(out, format)
	}
	sort.Strings(out)
	return out
}

func taterTVClientLogoOverlayRequested(r *http.Request) bool {
	return r != nil && strings.TrimSpace(r.URL.Query().Get("tater_client_logo_overlay")) == "1"
}

func taterTVHLSSegmentPath(requestPath string) (sessionID, relPath string, ok bool) {
	rest := strings.TrimPrefix(requestPath, "/api/tater/tv/channel/")
	parts := strings.Split(rest, "/")
	if len(parts) < 5 || parts[1] != "hls" {
		return "", "", false
	}
	session, err := url.PathUnescape(parts[2])
	if err != nil || session == "" {
		return "", "", false
	}
	relParts := []string{}
	for _, part := range parts[3:] {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "" {
			return "", "", false
		}
		relParts = append(relParts, decoded)
	}
	return taterTVSafeName(session, "live"), filepath.ToSlash(filepath.Join(relParts...)), true
}
