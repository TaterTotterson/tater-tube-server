package api

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// SwitchPlayerPackagePath serves random-access NSP bytes to a paired Retro
// player. The regular game catalog supplies the file ID and version; this
// endpoint uses the regular paired-player credentials and game catalog.
const SwitchPlayerPackagePath = "/api/v1/player/games/switch/files/"
const SwitchPlayerBundlePath = "/api/v1/player/games/switch/bundles/"

func (s *Server) SwitchPlayerPackageHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id, ok := strings.CutPrefix(r.URL.Path, SwitchPlayerPackagePath)
		bundleRequest := false
		if !ok {
			id, ok = strings.CutPrefix(r.URL.Path, SwitchPlayerBundlePath)
			bundleRequest = ok
		}
		if !ok || id == "" || strings.Contains(id, "/") || len(id) > 128 {
			http.NotFound(w, r)
			return
		}
		if s.configManager == nil {
			http.Error(w, "Server configuration unavailable", http.StatusServiceUnavailable)
			return
		}
		cfg := s.configManager.GetConfig()
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			token = strings.TrimSpace(r.Header.Get("X-Tater-Player-Token"))
		}
		player, paired := findTaterPlayerByToken(cfg, token)
		if !paired {
			http.Error(w, "Pair this player with the server", http.StatusUnauthorized)
			return
		}
		idx, dir := s.games.Snapshot()
		if idx == nil || idx.Settings.Root == "" || idx.Scanned.IsZero() || dir != s.gameDir() {
			http.Error(w, "Game library is unavailable", http.StatusServiceUnavailable)
			return
		}
		if bundleRequest {
			bundle, found := idx.SwitchInstallBundle(id)
			if !found {
				http.NotFound(w, r)
				return
			}
			s.touchTaterPlayer(player.ID)
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodHead {
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": bundle})
			return
		}
		var found bool
		for _, game := range idx.Catalog.Games {
			if game.System != "switch" {
				continue
			}
			for _, file := range game.Files {
				if file.ID == id && strings.EqualFold(filepath.Ext(file.Name), ".nsp") {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		s.touchTaterPlayer(player.ID)
		src, file, err := idx.Download(r.Context(), id, &s.games.Paks)
		if err != nil || file.Size <= 0 {
			http.Error(w, "Switch package is unavailable", http.StatusServiceUnavailable)
			return
		}
		defer src.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Game-Version", file.Version)
		http.ServeContent(w, r, file.Name, time.Time{}, io.NewSectionReader(src, 0, file.Size))
	})
}
