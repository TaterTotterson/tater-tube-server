package nzbfilesystem

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

// ActiveStream represents a file currently being streamed
type ActiveStream struct {
	ID                   string    `json:"id"`
	FilePath             string    `json:"file_path"`
	StartedAt            time.Time `json:"started_at"`
	LastActivity         time.Time `json:"last_activity"`
	Source               string    `json:"source"`
	PlayerID             string    `json:"player_id,omitempty"`
	UserName             string    `json:"user_name,omitempty"`
	MediaID              string    `json:"media_id,omitempty"`
	MediaTitle           string    `json:"media_title,omitempty"`
	MediaType            string    `json:"media_type,omitempty"`
	GameID               string    `json:"game_id,omitempty"`
	GameSystem           string    `json:"game_system,omitempty"`
	PlayedSeconds        int64     `json:"played_seconds,omitempty"`
	SeriesTitle          string    `json:"series_title,omitempty"`
	CategoryID           string    `json:"category_id,omitempty"`
	SourceIndex          int       `json:"source_index,omitempty"`
	MediaPath            string    `json:"media_path,omitempty"`
	Poster               string    `json:"poster,omitempty"`
	Backdrop             string    `json:"backdrop,omitempty"`
	ClientIP             string    `json:"client_ip,omitempty"`
	UserAgent            string    `json:"user_agent,omitempty"`
	TotalSize            int64     `json:"total_size"`
	BytesSent            int64     `json:"bytes_sent"`
	BytesDownloaded      int64     `json:"bytes_downloaded"`
	CurrentOffset        int64     `json:"current_offset"`
	BytesPerSecond       int64     `json:"bytes_per_second"`
	DownloadSpeed        int64     `json:"download_speed"`
	SpeedAvg             int64     `json:"speed_avg"`
	ETA                  int64     `json:"eta"` // Seconds remaining
	TotalConnections     int       `json:"total_connections"`
	BufferedOffset       int64     `json:"buffered_offset"`
	BufferedSeconds      int64     `json:"buffered_seconds,omitempty"`
	BufferTargetSeconds  int64     `json:"buffer_target_seconds,omitempty"`
	BufferUnderruns      int64     `json:"buffer_underruns,omitempty"`
	Status               string    `json:"status"` // e.g., "Buffering", "Streaming", "Stalled"
	PlaybackPosition     float64   `json:"playback_position_seconds"`
	PlaybackStart        float64   `json:"playback_start_seconds,omitempty"`
	MediaDuration        float64   `json:"media_duration_seconds,omitempty"`
	WatchedSeconds       float64   `json:"watched_seconds"`
	Transcoded           bool      `json:"transcoded"`
	TranscodeProfile     string    `json:"transcode_profile,omitempty"`
	TranscodeName        string    `json:"transcode_name,omitempty"`
	HardwareAccel        string    `json:"hardware_acceleration,omitempty"`
	HardwareDevice       string    `json:"hardware_device,omitempty"`
	VideoCodec           string    `json:"video_codec,omitempty"`
	VideoMode            string    `json:"video_mode,omitempty"`
	AudioMode            string    `json:"audio_mode,omitempty"`
	AudioCodec           string    `json:"audio_codec,omitempty"`
	AudioChannels        int       `json:"audio_channels,omitempty"`
	SourceWidth          int       `json:"source_width,omitempty"`
	SourceHeight         int       `json:"source_height,omitempty"`
	OutputWidth          int       `json:"output_width,omitempty"`
	OutputHeight         int       `json:"output_height,omitempty"`
	UpscalingRequested   string    `json:"upscaling_requested,omitempty"`
	UpscalingMethod      string    `json:"upscaling_method,omitempty"`
	UpscalingModel       string    `json:"upscaling_model,omitempty"`
	UpscalingActive      bool      `json:"upscaling_active"`
	HDREnhancement       string    `json:"hdr_enhancement,omitempty"`
	HDREnhancementActive bool      `json:"hdr_enhancement_active"`
	SourceVideoRange     string    `json:"source_video_range,omitempty"`
	OutputVideoRange     string    `json:"output_video_range,omitempty"`
	ToneMapped           bool      `json:"tone_mapped"`
	HardwareActive       bool      `json:"hardware_active"`
	IsActive             bool      `json:"is_active"`
	ActivityAgeSeconds   int64     `json:"activity_age_seconds"`
}

// ARRsRepairService abstracts the ARR repair operations needed by the filesystem.
type ARRsRepairService interface {
	TriggerFileRescan(ctx context.Context, pathForRescan string, relativePath string, metadataStr *string) error
}

// StreamTracker interface for tracking active streams
type StreamTracker interface {
	Add(filePath, source, userName, clientIP, userAgent string, totalSize int64) string
	UpdateProgress(id string, bytesRead int64)
	UpdateDownloadProgress(id string, bytesDownloaded int64)
	UpdateCurrentOffset(id string, offset int64)
	UpdateBufferedOffset(id string, offset int64)
	Remove(id string)
	IncArticlesDownloaded()
	IncArticlesPosted()
}

// normalizePath normalizes file paths for consistent database lookups
// Removes trailing slashes except for root path "/"
func normalizePath(path string) string {
	// Handle empty path
	if path == "" {
		return RootPath
	}

	// Handle root path - keep as is
	if path == RootPath {
		return path
	}

	// Replace backslashes with forward slashes first
	path = strings.ReplaceAll(path, "\\", "/")

	// Clean the path using filepath.Clean
	cleaned := filepath.Clean(path)

	// Remove trailing slashes and backslashes
	cleaned = strings.TrimRight(cleaned, "/\\")

	// Ensure we don't return empty string after trimming (e.g. if path was just slashes)
	if cleaned == "" || cleaned == "." {
		return RootPath
	}

	return cleaned
}
