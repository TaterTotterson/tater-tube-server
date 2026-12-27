package api

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
	"github.com/gofiber/fiber/v2"
)

const xbox360ChunkSize = 1 << 20

func (s *Server) handleXbox360Catalog(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	type installInfo struct {
		TitleID string  `json:"titleId"`
		Header  string  `json:"header"`
		Sizes   []int64 `json:"sizes"`
	}
	type gameRow struct {
		ID      string       `json:"id"`
		Title   string       `json:"title"`
		Art     string       `json:"art,omitempty"`
		Kind    string       `json:"kind"`
		Install *installInfo `json:"install,omitempty"`
	}
	games := make([]gameRow, 0)
	for _, game := range idx.Catalog.Games {
		files := idx.Xbox360GoD(game.ID)
		if files == nil {
			continue
		}
		row := gameRow{ID: game.ID, Title: game.Title, Art: game.Art, Kind: "retail"}
		if game.XboxTitleID != 0 {
			sizes := make([]int64, len(files))
			for i, file := range files {
				sizes[i] = file.Size
			}
			row.Install = &installInfo{fmt.Sprintf("%08X", game.XboxTitleID), files[0].Name, sizes}
		}
		games = append(games, row)
	}
	return RespondSuccess(c, fiber.Map{"games": games})
}

func xbox360Version(files []gamelibrary.File) string {
	hash := sha256.New()
	for _, file := range files {
		fmt.Fprintf(hash, "%s\x00%s\x00%d\x00", file.ID, file.Version, file.Size)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *Server) handleXbox360Manifest(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	files := idx.Xbox360GoD(c.Params("id"))
	if files == nil {
		return RespondError(c, 404, "XBOX360_PACKAGE", "This Xbox 360 package is unavailable", "")
	}
	source, header, err := idx.OpenConsoleFile(c.UserContext(), files[0].ID, &s.games.Paks)
	if err != nil {
		return RespondServiceUnavailable(c, "Cannot open the Xbox 360 package", "Check the file and TaterPak cache")
	}
	defer source.Close()
	var fields [0x3a9]byte
	if header != files[0] {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Xbox 360 Games.", "")
	}
	if _, err := io.ReadFull(source, fields[:]); err != nil || string(fields[:4]) != "LIVE" ||
		binary.BigEndian.Uint32(fields[0x344:]) != 0x7000 ||
		binary.BigEndian.Uint32(fields[0x39d:]) != uint32(len(files)-1) {
		return RespondError(c, 422, "XBOX360_FORMAT", "Expected a complete Games on Demand package", "")
	}
	titleID := binary.BigEndian.Uint32(fields[0x360:])
	var dataBytes uint64
	for _, file := range files[1:] {
		dataBytes += uint64(file.Size)
	}
	if titleID == 0 || dataBytes != binary.BigEndian.Uint64(fields[0x3a1:]) {
		return RespondError(c, 422, "XBOX360_FORMAT", "The package title ID or data size is invalid", "")
	}
	// The console constructs every destination path from these names and the
	// ordered member sizes. The wire format never carries an arbitrary path.
	manifest := make([]byte, 52, 52+4*len(files))
	copy(manifest, "GOD1")
	copy(manifest[4:12], fmt.Sprintf("%08X", titleID))
	copy(manifest[12:50], header.Name)
	binary.BigEndian.PutUint16(manifest[50:], uint16(len(files)))
	for _, file := range files {
		manifest = binary.BigEndian.AppendUint32(manifest, uint32(file.Size))
	}
	c.Set("X-Game-Version", xbox360Version(files))
	c.Type("bin")
	return c.Send(manifest)
}

func (s *Server) handleXbox360Data(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	files := idx.Xbox360GoD(c.Params("id"))
	if files == nil {
		return RespondError(c, 404, "XBOX360_PACKAGE", "This Xbox 360 package is unavailable", "")
	}
	part, partErr := strconv.Atoi(c.Query("part"))
	offset, offsetErr := strconv.ParseInt(c.Query("offset"), 10, 64)
	version := c.Query("version")
	if partErr != nil || part < 0 || part >= len(files) || offsetErr != nil || offset < 0 ||
		offset%xbox360ChunkSize != 0 || version == "" {
		return RespondValidationError(c, "A valid package member, offset and version are required", "")
	}
	if version != xbox360Version(files) {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Xbox 360 Games.", "")
	}
	file := files[part]
	if offset >= file.Size {
		return RespondError(c, 416, "XBOX360_RANGE", "The offset is outside the package member", "")
	}
	source, opened, err := idx.OpenConsoleFile(c.UserContext(), file.ID, &s.games.Paks)
	if err != nil {
		return RespondServiceUnavailable(c, "Cannot read the package member", "Check the file and TaterPak cache")
	}
	defer source.Close()
	if opened != file {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Xbox 360 Games.", "")
	}
	chunk := make([]byte, min(int64(xbox360ChunkSize), file.Size-offset))
	if _, err := source.ReadAt(chunk, offset); err != nil {
		return RespondServiceUnavailable(c, "Cannot read the package member", "Retry the download")
	}
	sum := sha256.Sum256(chunk)
	c.Set("X-Game-Version", version)
	c.Set("X-Game-SHA256", hex.EncodeToString(sum[:]))
	c.Type("bin")
	return c.Send(chunk)
}
