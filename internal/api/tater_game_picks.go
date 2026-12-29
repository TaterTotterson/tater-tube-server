package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"slices"
	"strings"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/gamelibrary"
)

// Game Center syncs one household history. A native port and the corresponding
// emulated ROM have separate save/activity keys but represent one title here.
func (s *Server) gamePickLibrary(profile string) (*gamelibrary.Index, map[string]gamelibrary.Activity) {
	if profile != taterDefaultProfileID {
		return nil, nil
	}
	idx, dir := s.games.Snapshot()
	if idx == nil || dir != s.gameDir() {
		return nil, nil
	}
	events, err := s.games.Activity(nil)
	if err != nil {
		return nil, nil
	}
	stats := make(map[string]gamelibrary.Activity, len(events))
	for key, event := range events {
		id, _, _ := strings.Cut(key, ":")
		row := stats[id]
		row.Seconds += event.Seconds
		row.Recent = max(row.Recent, event.Recent)
		row.Hidden = row.Hidden || event.Hidden
		row.Favorite = row.Favorite || event.Favorite
		stats[id] = row
	}
	return idx, stats
}

type playCandidate struct {
	ID          string `json:"id,omitempty"`
	Title       string `json:"title"`
	System      string `json:"system"`
	Genre       string `json:"genre,omitempty"`
	Description string `json:"description,omitempty"`
	Seconds     int64  `json:"seconds,omitempty"`
	Recent      int64  `json:"last_played_ms,omitempty"`
	Favorite    bool   `json:"favorite,omitempty"`
}

func played(a gamelibrary.Activity) bool { return a.Recent > 0 || a.Seconds > 0 || a.Favorite }

func gameMetadata(g gamelibrary.Game) playCandidate {
	return playCandidate{Title: retroArtText(g.Title, 120), System: g.System, Genre: retroArtText(g.Genre, 60)}
}

// Send a small rotating shortlist to the model even for large libraries.
// Reserve space for discovery beyond the most-played platform and genre.
func (s *Server) gamePickCandidates(profile string) ([]playCandidate, []playCandidate) {
	return s.gamePickCandidatesFor(profile, nil)
}

func (s *Server) gamePickCandidatesFor(profile string, supported map[string]bool) ([]playCandidate, []playCandidate) {
	idx, stats := s.gamePickLibrary(profile)
	if idx == nil {
		return nil, nil
	}
	var history []playCandidate
	genres, systems := map[string]int{}, map[string]int{}
	for id, a := range stats {
		if !played(a) || a.Hidden {
			continue
		}
		g, ok := idx.GameInfo(id)
		if !ok {
			continue
		}
		row := gameMetadata(g)
		row.Seconds, row.Recent, row.Favorite = a.Seconds, a.Recent, a.Favorite
		history = append(history, row)
		weight := 1 + int(min(8, a.Seconds/1800))
		if a.Favorite {
			weight += 5
		}
		if a.Recent > time.Now().AddDate(0, 0, -30).UnixMilli() {
			weight += 2
		}
		systems[g.System] += weight
		if g.Genre != "" {
			genres[strings.ToLower(g.Genre)] += weight
		}
	}
	slices.SortFunc(history, func(a, b playCandidate) int {
		return cmp.Or(cmp.Compare(b.Recent, a.Recent), cmp.Compare(a.Title, b.Title))
	})
	if len(history) > 24 {
		slices.SortFunc(history[12:], func(a, b playCandidate) int {
			if a.Favorite != b.Favorite {
				if a.Favorite {
					return -1
				}
				return 1
			}
			return cmp.Compare(b.Seconds, a.Seconds)
		})
		history = history[:24]
	}
	type choice struct {
		pos, score int
		tie        uint64
	}
	seed := maphash.MakeSeed()
	var pool []choice
	for i, g := range idx.Catalog.Games {
		a := stats[g.ID]
		if a.Hidden || played(a) || g.Title == "" || (supported != nil && !supported[g.System]) {
			continue
		}
		score := 3*genres[strings.ToLower(g.Genre)] + systems[g.System]
		pool = append(pool, choice{i, score, maphash.String(seed, g.ID)})
	}
	slices.SortFunc(pool, func(a, b choice) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.tie, b.tie)) })
	if len(pool) > 48 {
		slices.SortFunc(pool[32:], func(a, b choice) int { return cmp.Compare(a.tie, b.tie) })
		pool = pool[:48]
	}
	candidates := make([]playCandidate, 0, len(pool))
	for _, entry := range pool {
		g := idx.Catalog.Games[entry.pos]
		row := gameMetadata(g)
		row.ID = g.ID
		row.Description = retroArtText(g.Description, 140)
		candidates = append(candidates, row)
	}
	return history, candidates
}

type gamePick struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type xboxGamePick struct {
	gamePick
	Game    gamelibrary.Game    `json:"game"`
	Kind    string              `json:"kind,omitempty"`
	Install *xbox360PickInstall `json:"install,omitempty"`
}

type xbox360PickInstall struct {
	TitleID string  `json:"titleId"`
	Header  string  `json:"header"`
	Sizes   []int64 `json:"sizes"`
}

// Xbox uses the same rank and library IDs as other Retro players. Include
// launch metadata for its selected systems so each pick can open directly.
func (s *Server) xboxGamePicks(supported string, picks []gamePick) []xboxGamePick {
	rows := []xboxGamePick{}
	idx, dir := s.games.Snapshot()
	if idx == nil || dir != s.gameDir() {
		return rows
	}
	systems := map[string]bool{}
	for _, system := range strings.Split(supported, ",") {
		if system != "" {
			systems[system] = true
		}
	}
	wanted := map[string]gamelibrary.Game{}
	for _, pick := range picks {
		wanted[pick.ID] = gamelibrary.Game{}
	}
	for _, game := range idx.Catalog.Games {
		if _, ok := wanted[game.ID]; ok && systems[game.System] {
			wanted[game.ID] = gamelibrary.Game{ID: game.ID, System: game.System, Title: game.Title,
				XboxTitleID: game.XboxTitleID,
				Genre:       game.Genre, Art: game.Art, Files: idx.XboxBrowseFiles(game)}
		}
	}
	for _, pick := range picks {
		if game := wanted[pick.ID]; game.ID != "" {
			row := xboxGamePick{gamePick: pick, Game: game}
			if game.System == "xbox360" {
				files := idx.Xbox360GoD(game.ID)
				row.Kind = "retail"
				if files == nil {
					files = idx.Xbox360Arcade(game.ID)
					row.Kind = "arcade"
				}
				if files == nil || game.XboxTitleID == 0 {
					continue
				}
				sizes := make([]int64, len(files))
				for i, file := range files {
					sizes[i] = file.Size
				}
				row.Install = &xbox360PickInstall{
					TitleID: fmt.Sprintf("%08X", game.XboxTitleID),
					Header:  files[0].Name, Sizes: sizes,
				}
			}
			rows = append(rows, row)
		}
		if len(rows) == 6 {
			break
		}
	}
	return rows
}

func (s *Server) validGamePicks(profile string, picks []gamePick) []gamePick {
	valid := []gamePick{}
	if len(picks) == 0 {
		return valid
	}
	idx, stats := s.gamePickLibrary(profile)
	if idx == nil {
		return valid
	}
	seen := map[string]bool{}
	for _, pick := range picks {
		a := stats[pick.ID]
		if a.Hidden || played(a) || seen[pick.ID] || idx.GameTitle(pick.ID) == "" {
			continue
		}
		seen[pick.ID] = true
		pick.Reason = retroArtText(pick.Reason, 240)
		valid = append(valid, pick)
		if len(valid) == 6 {
			break
		}
	}
	return valid
}

func (s *Server) activeGamePicks(ctx context.Context, profile string) ([]gamePick, string) {
	raw, core, err := s.queueRepo.ActiveTaterGamePicks(ctx, profile, time.Now().UTC())
	var items []gamePick
	if err != nil || json.Unmarshal([]byte(raw), &items) != nil {
		return nil, ""
	}
	return s.validGamePicks(profile, items), core
}
