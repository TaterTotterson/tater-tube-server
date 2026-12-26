package cmd

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

func isGameDownloadStreamPath(requestPath string) bool {
	clean := strings.ToLower(path.Clean(requestPath))
	if id, ok := strings.CutPrefix(clean, "/api/v1/player/games/files/"); ok {
		return id != "" && !strings.Contains(id, "/")
	}
	if remainder, ok := strings.CutPrefix(clean, "/api/v1/player/games/xbox/"); ok {
		id, action, _ := strings.Cut(remainder, "/")
		return id != "" && action == "stream"
	}
	if remainder, ok := strings.CutPrefix(clean, "/api/game-library/taterpak/"); ok {
		id, format, _ := strings.Cut(remainder, "/")
		return id != "" && (format == "rom" || format == "tpak")
	}
	return false
}

// Run the same Fiber handlers and authorization middleware as other requests.
// Copy the stream directly because adaptor.FiberApp buffers Response.Body().
func serveGameDownloadStream(w http.ResponseWriter, r *http.Request, app *fiber.App) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	req := fasthttp.AcquireRequest()
	defer fasthttp.ReleaseRequest(req)
	req.Header.SetMethod(r.Method)
	req.SetRequestURI(r.URL.RequestURI())
	req.SetHost(r.Host)
	req.Header.SetHost(r.Host)
	for key, values := range r.Header {
		for _, value := range values {
			req.Header.Set(key, value)
		}
	}

	remote, err := net.ResolveTCPAddr("tcp", r.RemoteAddr)
	if err != nil {
		http.Error(w, "Invalid request address", http.StatusBadRequest)
		return
	}
	var request fasthttp.RequestCtx
	request.Init(req, remote, nil)
	ctx := app.AcquireCtx(&request)
	ctx.SetUserContext(r.Context())
	app.ReleaseCtx(ctx)
	app.Handler()(&request)

	response := &request.Response
	defer response.CloseBodyStream()
	response.Header.VisitAll(func(key, value []byte) {
		// The net/http writer supplies its own transport framing.
		if !strings.EqualFold(string(key), "Transfer-Encoding") {
			w.Header().Add(string(key), string(value))
		}
	})
	w.WriteHeader(response.StatusCode())
	if r.Method == http.MethodHead {
		return
	}
	if stream := response.BodyStream(); stream != nil {
		if err := http.NewResponseController(w).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return
		}
		if _, err := io.Copy(w, stream); err != nil && r.Context().Err() == nil {
			slog.WarnContext(r.Context(), "Game download stream interrupted", "path", r.URL.Path, "error", err)
		}
		return
	}
	_, _ = w.Write(response.Body())
}
