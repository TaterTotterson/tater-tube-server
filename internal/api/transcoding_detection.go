package api

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
)

type transcodeHardwareOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Device    string `json:"device,omitempty"`
	Status    string `json:"status"`
	Details   string `json:"details,omitempty"`
}

type transcodeHardwareStatus struct {
	FFmpegPath      string `json:"ffmpeg_path"`
	FFmpegAvailable bool   `json:"ffmpeg_available"`
	Current         string `json:"current"`
	CurrentDevice   string `json:"current_device,omitempty"`
}

type transcodeHardwareDetection struct {
	transcodeHardwareStatus
	Recommended       string                    `json:"recommended"`
	RecommendedDevice string                    `json:"recommended_device,omitempty"`
	Options           []transcodeHardwareOption `json:"options"`
	Notes             []string                  `json:"notes,omitempty"`
}

func (s *Server) handleGetTranscodingStatus(c *fiber.Ctx) error {
	if s.configManager == nil {
		return RespondServiceUnavailable(c, "Configuration management not available", "CONFIG_UNAVAILABLE")
	}
	cfg := s.configManager.GetConfig()
	if cfg == nil {
		return RespondInternalError(c, "Configuration not available", "CONFIG_NOT_FOUND")
	}
	return RespondSuccess(c, readTranscodingStatus(cfg.Transcoding))
}

func (s *Server) handleDetectTranscodingHardware(c *fiber.Ctx) error {
	if s.configManager == nil {
		return RespondServiceUnavailable(c, "Configuration management not available", "CONFIG_UNAVAILABLE")
	}
	cfg := s.configManager.GetConfig()
	if cfg == nil {
		return RespondInternalError(c, "Configuration not available", "CONFIG_NOT_FOUND")
	}
	return RespondSuccess(c, detectTranscodingHardware(cfg.Transcoding))
}

// readTranscodingStatus only reads configuration and checks the executable path.
// Idle status requests should never run an encoder probe or initialize a GPU.
func readTranscodingStatus(cfg config.TranscodingConfig) transcodeHardwareStatus {
	ffmpegPath := effectiveFFmpegPath(cfg.FFmpegPath)
	current := strings.TrimSpace(cfg.HardwareAcceleration)
	if current == "" {
		current = "none"
	}

	_, err := exec.LookPath(ffmpegPath)
	return transcodeHardwareStatus{
		FFmpegPath:      ffmpegPath,
		FFmpegAvailable: err == nil,
		Current:         current,
		CurrentDevice:   strings.TrimSpace(cfg.HardwareDevice),
	}
}

func detectTranscodingHardware(cfg config.TranscodingConfig) transcodeHardwareDetection {
	result := transcodeHardwareDetection{
		transcodeHardwareStatus: readTranscodingStatus(cfg),
		Recommended:             "none",
	}
	if !result.FFmpegAvailable {
		result.Options = []transcodeHardwareOption{
			{ID: "none", Label: "Software x264", Available: false, Status: "FFmpeg not found"},
		}
		result.Notes = append(result.Notes, "Install FFmpeg or set the FFmpeg path before enabling transcoding.")
		return result
	}
	ffmpegPath := result.FFmpegPath
	encoders := ffmpegOutput(ffmpegPath, "-hide_banner", "-encoders")
	hwaccels := ffmpegOutput(ffmpegPath, "-hide_banner", "-hwaccels")
	gpus := detectDRMGPUVendors()
	hasDRI := hasDRIRenderDevice()
	// Hardware detection verifies encoder availability with a small, fixed
	// profile. Playback separately probes the requested resolution before using
	// an encoder, so selecting a 4K fallback profile cannot make a usable GPU
	// appear unavailable merely because the capability check exhausts memory.
	profile := transcodeHardwareDetectionProfile()

	options := []transcodeHardwareOption{
		softwareOption(encoders),
		nvencOption(ffmpegPath, cfg, profile, encoders),
		vaapiOption(ffmpegPath, cfg, profile, encoders, hwaccels, gpus, hasDRI),
		qsvOption(ffmpegPath, cfg, profile, encoders, hwaccels, gpus, hasDRI),
		videotoolboxOption(ffmpegPath, cfg, profile, encoders),
		v4l2m2mOption(ffmpegPath, cfg, profile, encoders),
	}
	result.Options = options
	result.Notes = append(result.Notes, "Hardware readiness is checked with a lightweight 480p probe; playback validates the requested profile.")

	if opt := firstAvailable(options, "videotoolbox"); runtime.GOOS == "darwin" && opt != nil {
		result.Recommended = opt.ID
		result.RecommendedDevice = opt.Device
		return result
	}
	for _, id := range []string{"nvenc", "qsv", "vaapi", "v4l2m2m", "none"} {
		if opt := firstAvailable(options, id); opt != nil {
			result.Recommended = opt.ID
			result.RecommendedDevice = opt.Device
			return result
		}
	}
	result.Notes = append(result.Notes, "No usable H.264 encoder was detected.")
	return result
}

func transcodeHardwareDetectionProfile() transcodeProfile {
	return transcodeProfiles["crt_480p"]
}

func softwareOption(encoders string) transcodeHardwareOption {
	if hasFFmpegEncoder(encoders, "libx264") {
		return transcodeHardwareOption{ID: "none", Label: "Software x264", Available: true, Status: "Available", Details: "Uses CPU encoding."}
	}
	return transcodeHardwareOption{ID: "none", Label: "Software x264", Available: false, Status: "Missing libx264 encoder"}
}

func nvencOption(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, encoders string) transcodeHardwareOption {
	opt := transcodeHardwareOption{ID: "nvenc", Label: "NVIDIA NVENC"}
	if !hasFFmpegEncoder(encoders, "h264_nvenc") {
		opt.Status = "Missing FFmpeg encoder"
		return opt
	}
	if !hasNvidiaDevice() {
		opt.Status = "Encoder present, NVIDIA device not visible"
		opt.Details = "Map the NVIDIA device/runtime into the container."
		return opt
	}
	if ok, reason := probeTranscodeEncoder(context.Background(), ffmpegPath, cfg, profile, "nvenc"); !ok {
		opt.Status = "Encoder probe failed"
		opt.Details = reason
		return opt
	}
	opt.Available = true
	opt.Status = "Available"
	return opt
}

func qsvOption(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, encoders, hwaccels string, gpus []drmGPUVendor, hasDRI bool) transcodeHardwareOption {
	opt := transcodeHardwareOption{ID: "qsv", Label: "Intel Quick Sync"}
	if !hasFFmpegEncoder(encoders, "h264_qsv") {
		opt.Status = "Missing FFmpeg encoder"
		return opt
	}
	if !strings.Contains(strings.ToLower(hwaccels), "qsv") {
		opt.Status = "Missing FFmpeg QSV acceleration"
		return opt
	}
	if !hasDRI {
		opt.Status = "Encoder present, /dev/dri not visible"
		return opt
	}
	device, reason, ok := probeTranscodeEncoderDevices(
		ffmpegPath, cfg, profile, "qsv",
		candidateDRIRenderDevices(gpus, []string{"intel"}, cfg.HardwareDevice),
	)
	if !ok {
		opt.Status = "Encoder probe failed"
		opt.Details = reason
		return opt
	}
	opt.Available = true
	opt.Device = device
	opt.Status = "Available"
	opt.Details = "Uses a QSV device derived from Intel VAAPI."
	return opt
}

func vaapiOption(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, encoders, hwaccels string, gpus []drmGPUVendor, hasDRI bool) transcodeHardwareOption {
	opt := transcodeHardwareOption{ID: "vaapi", Label: "VAAPI"}
	if !hasFFmpegEncoder(encoders, "h264_vaapi") {
		opt.Status = "Missing FFmpeg encoder"
		return opt
	}
	if !strings.Contains(strings.ToLower(hwaccels), "vaapi") {
		opt.Status = "Missing FFmpeg VAAPI acceleration"
		return opt
	}
	if !hasDRI {
		opt.Status = "Encoder present, /dev/dri not visible"
		return opt
	}
	device, reason, ok := probeTranscodeEncoderDevices(
		ffmpegPath, cfg, profile, "vaapi",
		candidateDRIRenderDevices(gpus, []string{"intel", "amd"}, cfg.HardwareDevice),
	)
	if !ok {
		opt.Status = "Encoder probe failed"
		opt.Details = reason
		return opt
	}
	opt.Available = true
	opt.Device = device
	opt.Status = "Available"
	return opt
}

func videotoolboxOption(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, encoders string) transcodeHardwareOption {
	opt := transcodeHardwareOption{ID: "videotoolbox", Label: "Apple VideoToolbox"}
	if runtime.GOOS != "darwin" {
		opt.Status = "Not macOS"
		return opt
	}
	if !hasFFmpegEncoder(encoders, "h264_videotoolbox") {
		opt.Status = "Missing FFmpeg encoder"
		return opt
	}
	if ok, reason := probeTranscodeEncoder(context.Background(), ffmpegPath, cfg, profile, "videotoolbox"); !ok {
		opt.Status = "Encoder probe failed"
		opt.Details = reason
		return opt
	}
	opt.Available = true
	opt.Status = "Available"
	return opt
}

func v4l2m2mOption(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, encoders string) transcodeHardwareOption {
	opt := transcodeHardwareOption{ID: "v4l2m2m", Label: "Linux V4L2 M2M"}
	if runtime.GOOS != "linux" {
		opt.Status = "Not Linux"
		return opt
	}
	if !hasFFmpegEncoder(encoders, "h264_v4l2m2m") {
		opt.Status = "Missing FFmpeg encoder"
		return opt
	}
	devices, _ := filepath.Glob("/dev/video*")
	if len(devices) == 0 {
		opt.Status = "Encoder present, /dev/video devices not visible"
		return opt
	}
	if ok, reason := probeTranscodeEncoder(context.Background(), ffmpegPath, cfg, profile, "v4l2m2m"); !ok {
		opt.Status = "Encoder probe failed"
		opt.Details = reason
		return opt
	}
	opt.Available = true
	opt.Device = devices[0]
	opt.Status = "Available"
	return opt
}

func ffmpegOutput(ffmpegPath string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, ffmpegPath, args...).CombinedOutput()
	return string(out)
}

func hasFFmpegEncoder(encoders, name string) bool {
	for _, line := range strings.Split(encoders, "\n") {
		fields := strings.Fields(line)
		for _, field := range fields {
			if field == name {
				return true
			}
		}
	}
	return false
}

func firstAvailable(options []transcodeHardwareOption, id string) *transcodeHardwareOption {
	for i := range options {
		if options[i].ID == id && options[i].Available {
			return &options[i]
		}
	}
	return nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasDRIRenderDevice() bool {
	return len(driRenderDevices()) > 0
}

func hasNvidiaDevice() bool {
	if devices, _ := filepath.Glob("/dev/nvidia*"); len(devices) > 0 {
		return true
	}
	_, err := exec.LookPath("nvidia-smi")
	return err == nil
}

type drmGPUVendor struct {
	RenderDevice string
	Vendor       string
}

func detectDRMGPUVendors() []drmGPUVendor {
	paths, _ := filepath.Glob("/sys/class/drm/renderD*/device/vendor")
	gpus := make([]drmGPUVendor, 0, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		gpus = append(gpus, drmGPUVendor{
			RenderDevice: "/dev/dri/" + filepath.Base(filepath.Dir(filepath.Dir(path))),
			Vendor:       vendorName(strings.TrimSpace(string(raw))),
		})
	}
	return gpus
}

func vendorName(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "0x8086":
		return "intel"
	case "0x1002", "0x1022":
		return "amd"
	case "0x10de":
		return "nvidia"
	default:
		return strings.ToLower(strings.TrimSpace(id))
	}
}

func hasGPUVendor(gpus []drmGPUVendor, vendor string) bool {
	for _, gpu := range gpus {
		if gpu.Vendor == vendor {
			return true
		}
	}
	return false
}

func firstDRIRenderDeviceForVendor(gpus []drmGPUVendor, vendor string) string {
	for _, gpu := range gpus {
		if gpu.Vendor == vendor && pathExists(gpu.RenderDevice) {
			return gpu.RenderDevice
		}
	}
	return ""
}

func candidateDRIRenderDevices(gpus []drmGPUVendor, preferredVendors []string, configuredDevice string) []string {
	candidates := make([]string, 0)
	appendCandidate := func(device string, requireExists bool) {
		device = strings.TrimSpace(device)
		if device == "" || (requireExists && !pathExists(device)) {
			return
		}
		for _, existing := range candidates {
			if existing == device {
				return
			}
		}
		candidates = append(candidates, device)
	}

	// A saved render node is a preference, not a hard lock. If it is stale or
	// points at the wrong GPU, continue probing visible devices.
	appendCandidate(configuredDevice, false)
	for _, vendor := range preferredVendors {
		for _, gpu := range gpus {
			if gpu.Vendor == vendor {
				appendCandidate(gpu.RenderDevice, true)
			}
		}
	}
	for _, device := range driRenderDevices() {
		appendCandidate(device, true)
	}
	return candidates
}

func probeTranscodeEncoderDevices(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, accel string, devices []string) (string, string, bool) {
	return probeTranscodeEncoderDevicesCodec(ffmpegPath, cfg, profile, accel, transcodeCodecH264, devices)
}

func probeTranscodeEncoderDevicesCodec(ffmpegPath string, cfg config.TranscodingConfig, profile transcodeProfile, accel, preferredCodec string, devices []string) (string, string, bool) {
	if len(devices) == 0 {
		return "", "no DRM render devices found", false
	}

	failures := make([]string, 0, len(devices))
	for _, device := range devices {
		probeCfg := cfg
		probeCfg.HardwareDevice = device
		if ok, reason := probeTranscodeEncoderCodec(context.Background(), ffmpegPath, probeCfg, profile, accel, preferredCodec); ok {
			return device, "", true
		} else {
			failures = append(failures, device+": "+reason)
		}
	}
	return "", truncateProbeReason(strings.Join(failures, " | ")), false
}

func firstDRIRenderDevice() string {
	devices := driRenderDevices()
	if len(devices) == 0 {
		return "/dev/dri/renderD128"
	}
	return devices[0]
}

func driRenderDevices() []string {
	devices, _ := filepath.Glob("/dev/dri/renderD*")
	return devices
}
