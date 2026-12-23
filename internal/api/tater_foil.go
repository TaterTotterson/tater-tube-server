package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/TaterTotterson/tater-tube-server/internal/taterfoil"
	"github.com/gofiber/fiber/v2"
)

const FoilPath = "/api/tater-foil/"

func (s *Server) foilLibrary() *gamelibrary.Index {
	idx, dir := s.games.Snapshot()
	if idx == nil || dir != s.gameDir() || idx.Scanned.IsZero() || idx.Settings.Root == "" || s.gameStorageErr != nil {
		return nil
	}
	return idx
}

// The dashboard is the only place that can change sharing settings.
func (s *Server) foilSettings(c *fiber.Ctx) error {
	c.Set("Cache-Control", "private, no-store")
	if s.gameStorageErr != nil {
		return RespondServiceUnavailable(c, "Game library storage unavailable", "")
	}
	var change *taterfoil.Update
	if c.Method() == http.MethodPost {
		if !gameOriginOK(c) || c.Get("Sec-Fetch-Site") == "cross-site" {
			return RespondForbidden(c, "Open Tater Foil from the server dashboard", "")
		}
		change = new(taterfoil.Update)
		if !c.Is("json") || len(c.Body()) > 4096 || json.Unmarshal(c.Body(), change) != nil {
			return RespondBadRequest(c, "Invalid Tater Foil settings", "")
		}
	}
	shop, err := s.foil.Settings(s.gameDir(), change)
	if errors.Is(err, taterfoil.ErrStorage) {
		return RespondServiceUnavailable(c, err.Error(), "")
	}
	if err != nil {
		return RespondBadRequest(c, err.Error(), "")
	}
	idx := s.foilLibrary()
	return RespondSuccess(c, struct {
		taterfoil.Options
		Configured     bool           `json:"configured"`
		Ready          bool           `json:"ready"`
		Counts         map[string]int `json:"counts"`
		Path           string         `json:"path"`
		Host           string         `json:"host,omitempty"`
		WelcomeMessage string         `json:"welcomeMessage"`
	}{
		Options:        shop.Options,
		Configured:     shop.Configured(),
		Ready:          idx != nil,
		Counts:         taterfoil.Counts(idx),
		Path:           FoilPath + "sh.tfl",
		Host:           foilHost(c.Hostname()),
		WelcomeMessage: shop.WelcomeMessage(),
	})
}

// A local Mac dashboard opens on loopback. Suggest an active Ethernet or
// Wi-Fi address for the console, never a Docker bridge or VPN address.
func foilHost(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if runtime.GOOS != "darwin" || (host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "[::1]") {
		return ""
	}
	interfaces, _ := net.Interfaces()
	for _, nic := range interfaces {
		if nic.Flags&net.FlagUp == 0 || !strings.HasPrefix(nic.Name, "en") {
			continue
		}
		addrs, _ := nic.Addrs()
		for _, addr := range addrs {
			if ip, ok := addr.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsPrivate() {
				return ip.IP.String()
			}
		}
	}
	return ""
}

// Use the native HTTP listener for range requests. Tinfoil authenticates to
// the catalog separately from players and dashboard sessions.
func (s *Server) TaterFoilHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+FoilPath+"sh.tfl", s.foilCatalog)
	mux.HandleFunc("GET "+FoilPath+"sh.json", s.foilCatalog)
	mux.HandleFunc("GET "+FoilPath+"files/{system}/{game}/{token}/{name}", s.foilFile)
	return mux
}

func (s *Server) activeShop(w http.ResponseWriter, r *http.Request) (taterfoil.Shop, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.gameStorageErr == nil && !s.config.Processor {
		shop, err := s.foil.Settings(s.gameDir(), nil)
		if err == nil && shop.Enabled {
			return shop, true
		}
	}
	http.NotFound(w, r)
	return taterfoil.Shop{}, false
}

func (s *Server) foilCatalog(w http.ResponseWriter, r *http.Request) {
	shop, ok := s.activeShop(w, r)
	if !ok {
		return
	}
	user, password, ok := r.BasicAuth()
	if !ok || !shop.Authenticate(user, password) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Tater Foil"`)
		http.Error(w, "Tater Foil login required", http.StatusUnauthorized)
		return
	}
	idx := s.foilLibrary()
	if idx == nil {
		http.Error(w, "Scan a ROM folder in Game Library first", http.StatusServiceUnavailable)
		return
	}
	// Use the address the Switch reached, including the external Docker port.
	base := url.URL{Scheme: "http", Host: r.Host, Path: strings.TrimSuffix(FoilPath, "/")}
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		base.Scheme = "https"
	}
	if base.Hostname() == "" || strings.ContainsAny(r.Host, "/@?#\\") {
		http.Error(w, "Invalid server address", http.StatusBadRequest)
		return
	}
	data, err := json.Marshal(shop.Catalog(idx, base.String()))
	if strings.HasSuffix(r.URL.Path, ".tfl") {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="sh.tfl"`)
		if err == nil {
			data, err = taterfoil.Encode(data)
		}
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	if err != nil {
		http.Error(w, "Could not create the shop catalog", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Server) foilFile(w http.ResponseWriter, r *http.Request) {
	shop, ok := s.activeShop(w, r)
	if !ok {
		return
	}
	idx := s.foilLibrary()
	file, ok := shop.Resolve(idx, r.PathValue("system"), r.PathValue("game"), r.PathValue("token"), r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	src, meta, err := idx.Download(r.Context(), file.ID, &s.games.Paks)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer src.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": meta.Name}))
	http.ServeContent(w, r, meta.Name, time.Time{}, io.NewSectionReader(src, 0, meta.Size))
}
