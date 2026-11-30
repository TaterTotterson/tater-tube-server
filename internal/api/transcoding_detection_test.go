package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
)

func TestTranscodingStatusDoesNotRunFFmpeg(t *testing.T) {
	root := t.TempDir()
	ffmpeg := filepath.Join(root, "ffmpeg")
	require.NoError(t, os.WriteFile(ffmpeg, []byte(`#!/bin/sh
touch "${0}.called"
printf ' V..... libx264\n'
`), 0755))
	cfg := config.DefaultConfig(root)
	cfg.Transcoding.FFmpegPath = ffmpeg
	cfg.Transcoding.HardwareAcceleration = "nvenc"
	s := &Server{configManager: config.NewManager(cfg, "")}
	app := fiber.New()
	app.Get("/status", s.handleGetTranscodingStatus)
	app.Get("/detect", s.handleDetectTranscodingHardware)

	status, err := app.Test(httptest.NewRequest("GET", "/status", nil))
	require.NoError(t, err)
	defer status.Body.Close()
	require.Equal(t, 200, status.StatusCode)
	var response struct {
		Data transcodeHardwareStatus
	}
	require.NoError(t, json.NewDecoder(status.Body).Decode(&response))
	require.True(t, response.Data.FFmpegAvailable)
	require.Equal(t, "nvenc", response.Data.Current)
	require.Equal(t, ffmpeg, response.Data.FFmpegPath)
	require.NoFileExists(t, ffmpeg+".called")

	detection, err := app.Test(httptest.NewRequest("GET", "/detect", nil))
	require.NoError(t, err)
	defer detection.Body.Close()
	require.Equal(t, 200, detection.StatusCode)
	var detected struct {
		Data transcodeHardwareDetection
	}
	require.NoError(t, json.NewDecoder(detection.Body).Decode(&detected))
	require.True(t, detected.Data.FFmpegAvailable)
	require.Equal(t, "nvenc", detected.Data.Current)
	require.FileExists(t, ffmpeg+".called")
}
