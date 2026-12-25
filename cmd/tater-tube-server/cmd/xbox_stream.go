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

func isXboxInstallStreamPath(requestPath string) bool {
	remainder, ok := strings.CutPrefix(strings.ToLower(path.Clean(requestPath)), "/api/v1/player/games/xbox/")
	id, action, hasAction := strings.Cut(remainder, "/")
	return ok && hasAction && id != "" && action == "stream"
}

// Keep Fiber's paired-player middleware and Xbox handler. Copy the resulting
// stream directly because adaptor.FiberApp buffers Response.Body() in memory.
func serveXboxInstallStream(w http.ResponseWriter, r *http.Request, app *fiber.App) {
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
			slog.WarnContext(r.Context(), "Xbox install stream interrupted", "error", err)
		}
		return
	}
	_, _ = w.Write(response.Body())
}
