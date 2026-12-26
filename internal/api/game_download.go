package api

import (
	"archive/zip"
	"bufio"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"path"
	"strings"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
)

// This route lives behind the dashboard's normal workspace authentication.
// Attachments go straight to the browser, including large disc images.
func (s *Server) handleGameDownload(c *fiber.Ctx) error {
	if !gameOriginOK(c) || c.Get("Sec-Fetch-Site") == "cross-site" {
		return RespondForbidden(c, "Open TaterPak on the server dashboard", "")
	}
	idx, dir := s.games.Snapshot()
	if idx == nil || dir != s.gameDir() || s.gameStorageErr != nil {
		return c.SendStatus(404)
	}
	id := c.Params("id")
	files := idx.DownloadFiles(id)
	if len(files) == 0 {
		return c.SendStatus(404)
	}
	ctx := c.UserContext()
	c.Set("Cache-Control", "private, no-store")
	c.Set("X-Content-Type-Options", "nosniff")
	attachment := func(name, kind string) {
		c.Set("Content-Type", kind)
		c.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	}
	open := func(id string) (io.ReadCloser, gamelibrary.File, error) {
		return idx.StreamDownload(ctx, id, &s.games.Paks)
	}
	switch c.Params("format") {
	case "tpak":
		if archives := idx.DownloadGoDArchives(id); len(archives) > 0 {
			files = archives
			open = func(id string) (io.ReadCloser, gamelibrary.File, error) {
				return idx.OpenGoDArchive(ctx, id)
			}
			break
		}
		f, meta, err := idx.DownloadArchive(ctx, id)
		if err != nil {
			return c.SendStatus(404)
		}
		attachment(meta.Name, "application/octet-stream")
		return c.SendStream(f, int(meta.Size))
	case "rom":
	default:
		return c.SendStatus(404)
	}

	first, meta, err := open(files[0].ID)
	if err != nil {
		return RespondServiceUnavailable(c, "Could not open the game", "Rescan the library and check the game or archive")
	}
	if len(files) == 1 {
		attachment(meta.Name, "application/octet-stream")
		c.Response().ImmediateHeaderFlush = true
		return c.SendStream(first, int(meta.Size))
	}
	// Keep companion files and relative paths together. Stream a ZIP with
	// uncompressed entries to avoid buffering or recompressing disc images.
	for _, file := range files {
		if !fs.ValidPath(file.Name) || file.Name == "." || strings.ContainsAny(file.Name, "\\:") {
			first.Close()
			return c.SendStatus(422)
		}
	}
	attachment(strings.TrimSuffix(meta.Name, path.Ext(meta.Name))+".zip", "application/zip")
	c.Response().ImmediateHeaderFlush = true
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		z := zip.NewWriter(w)
		for n, file := range files {
			src, size := first, meta.Size
			if n > 0 {
				next, info, err := open(file.ID)
				if err != nil {
					slog.Warn("Could not open game companion", "error", err)
					return
				}
				src, size = next, info.Size
			}
			if size != file.Size {
				src.Close()
				return
			}
			entry, err := z.CreateHeader(&zip.FileHeader{Name: file.Name, Method: zip.Store})
			if err == nil {
				_, err = io.CopyN(entry, src, file.Size)
			}
			src.Close()
			if err != nil {
				return
			} // never publish a complete ZIP with missing members
		}
		_ = z.Close()
	})
	return nil
}
