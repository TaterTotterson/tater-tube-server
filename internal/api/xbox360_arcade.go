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

func (s *Server) handleXbox360ArcadeCatalog(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	type installInfo struct {
		TitleID string  `json:"titleId"`
		Header  string  `json:"header"`
		Sizes   []int64 `json:"sizes"`
	}
	type gameRow struct {
		ID      string      `json:"id"`
		Title   string      `json:"title"`
		Art     string      `json:"art,omitempty"`
		Kind    string      `json:"kind"`
		Install installInfo `json:"install"`
	}
	games := make([]gameRow, 0)
	for _, game := range idx.Catalog.Games {
		files := idx.Xbox360Arcade(game.ID)
		if files == nil {
			continue
		}
		games = append(games, gameRow{
			ID: game.ID, Title: game.Title, Art: game.Art, Kind: "arcade",
			Install: installInfo{fmt.Sprintf("%08X", game.XboxTitleID), files[0].Name, []int64{files[0].Size}},
		})
	}
	return RespondSuccess(c, fiber.Map{"games": games})
}

func (s *Server) handleXbox360ArcadeManifest(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	files := idx.Xbox360Arcade(c.Params("id"))
	if files == nil {
		return RespondError(c, 404, "XBOX360_ARCADE_PACKAGE", "This Arcade package is unavailable", "")
	}
	source, opened, err := idx.OpenConsoleFile(c.UserContext(), files[0].ID, &s.games.Paks)
	if err != nil {
		return RespondServiceUnavailable(c, "Cannot open the Arcade package", "Check the file and TaterPak cache")
	}
	defer source.Close()
	if opened != files[0] {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Arcade games.", "")
	}
	var fields [0x364]byte
	if _, err := io.ReadFull(source, fields[:]); err != nil || string(fields[:4]) != "LIVE" ||
		binary.BigEndian.Uint32(fields[0x340:]) != 0xad0e ||
		binary.BigEndian.Uint32(fields[0x344:]) != 0xd0000 ||
		binary.BigEndian.Uint32(fields[0x360:]) == 0 {
		return RespondError(c, 422, "XBOX360_FORMAT", "Expected an Xbox Live Arcade package", "")
	}
	titleID := binary.BigEndian.Uint32(fields[0x360:])
	manifest := make([]byte, 59)
	copy(manifest, "ARC1")
	copy(manifest[4:12], fmt.Sprintf("%08X", titleID))
	copy(manifest[12:55], files[0].Name)
	binary.BigEndian.PutUint32(manifest[55:], uint32(files[0].Size))
	c.Set("X-Game-Version", xbox360Version(files))
	c.Type("bin")
	return c.Send(manifest)
}

func (s *Server) handleXbox360ArcadeData(c *fiber.Ctx) error {
	idx := c.Locals("gameIndex").(*gamelibrary.Index)
	files := idx.Xbox360Arcade(c.Params("id"))
	if files == nil {
		return RespondError(c, 404, "XBOX360_ARCADE_PACKAGE", "This Arcade package is unavailable", "")
	}
	offset, offsetErr := strconv.ParseInt(c.Query("offset"), 10, 64)
	version := c.Query("version")
	if offsetErr != nil || offset < 0 || offset%xbox360ChunkSize != 0 || version == "" {
		return RespondValidationError(c, "A valid offset and version are required", "")
	}
	if version != xbox360Version(files) {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Arcade games.", "")
	}
	file := files[0]
	if offset >= file.Size {
		return RespondError(c, 416, "XBOX360_RANGE", "The offset is outside the Arcade package", "")
	}
	source, opened, err := idx.OpenConsoleFile(c.UserContext(), file.ID, &s.games.Paks)
	if err != nil {
		return RespondServiceUnavailable(c, "Cannot read the Arcade package", "Check the file and TaterPak cache")
	}
	defer source.Close()
	if opened != file {
		return RespondError(c, 409, "XBOX360_CHANGED", "The package changed. Refresh Arcade games.", "")
	}
	chunk := make([]byte, min(int64(xbox360ChunkSize), file.Size-offset))
	if _, err := source.ReadAt(chunk, offset); err != nil {
		return RespondServiceUnavailable(c, "Cannot read the Arcade package block", "Retry the download")
	}
	sum := sha256.Sum256(chunk)
	c.Set("X-Game-Version", version)
	c.Set("X-Game-SHA256", hex.EncodeToString(sum[:]))
	c.Type("bin")
	return c.Send(chunk)
}
