package api

import (
	"math/rand"
	"reflect"
	"testing"
	"time"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

func TestTaterTVSeasonalCalendar(t *testing.T) {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		when    time.Time
		holiday *taterTVHoliday
		next    time.Time
	}{
		{"February starts at local midnight", time.Date(2026, 2, 1, 0, 0, 0, 0, loc), &taterTVValentines, time.Date(2026, 3, 1, 0, 0, 0, 0, loc)},
		{"February includes leap day", time.Date(2028, 2, 29, 23, 59, 0, 0, loc), &taterTVValentines, time.Date(2028, 3, 1, 0, 0, 0, 0, loc)},
		{"regular lineup resumes in March", time.Date(2028, 3, 1, 0, 0, 0, 0, loc), nil, time.Date(2028, 10, 1, 0, 0, 0, 0, loc)},
		{"before October", time.Date(2026, 9, 30, 23, 59, 0, 0, loc), nil, time.Date(2026, 10, 1, 0, 0, 0, 0, loc)},
		{"Halloween", time.Date(2026, 10, 1, 0, 0, 0, 0, loc), &taterTVHalloween, time.Date(2026, 11, 1, 0, 0, 0, 0, loc)},
		{"before Thanksgiving week", time.Date(2026, 11, 22, 23, 59, 0, 0, loc), nil, time.Date(2026, 11, 23, 0, 0, 0, 0, loc)},
		{"Thanksgiving week", time.Date(2026, 11, 26, 12, 0, 0, 0, loc), &taterTVThanksgiving, time.Date(2026, 11, 30, 0, 0, 0, 0, loc)},
		{"after Thanksgiving", time.Date(2026, 11, 30, 0, 0, 0, 0, loc), nil, time.Date(2026, 12, 1, 0, 0, 0, 0, loc)},
		{"Christmas", time.Date(2026, 12, 1, 0, 0, 0, 0, loc), &taterTVChristmas, time.Date(2027, 1, 1, 0, 0, 0, 0, loc)},
		{"late Thanksgiving ends at December", time.Date(2030, 11, 30, 23, 59, 0, 0, loc), &taterTVThanksgiving, time.Date(2030, 12, 1, 0, 0, 0, 0, loc)},
		{"Christmas after a late Thanksgiving", time.Date(2030, 12, 1, 0, 0, 0, 0, loc), &taterTVChristmas, time.Date(2031, 1, 1, 0, 0, 0, 0, loc)},
		{"new year", time.Date(2027, 1, 1, 0, 0, 0, 0, loc), nil, time.Date(2027, 2, 1, 0, 0, 0, 0, loc)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			holiday, next := taterTVHolidayAt(tt.when)
			if holiday != tt.holiday || !next.Equal(tt.next) {
				t.Fatalf("got holiday %v until %v, want %v until %v", holiday, next, tt.holiday, tt.next)
			}
		})
	}
}

func TestTaterTVSeasonalChannels(t *testing.T) {
	movies := []taterUsenetItem{{Title: "Movie"}}
	series := []taterTVEpisodeGroup{{Title: "Series"}}
	sources := []taterTVNumberedSource{
		{Number: "01", Source: taterTVSource{SourceType: "custom", Programs: movies}},
		{Number: "02", Source: taterTVSource{SourceType: "auto", Programs: movies, Groups: series}},
		{Number: "03", Source: taterTVSource{SourceType: "auto", Programs: movies}},
		{Number: "04", Source: taterTVSource{SourceType: "auto_theme", Groups: series}},
		{Number: "05", Source: taterTVSource{SourceType: "auto", Groups: series}},
		{Number: "06", Source: taterTVSource{SourceType: "auto", Programs: movies}},
		{Number: "07", Source: taterTVSource{SourceType: "auto", Groups: series}},
	}
	if got, want := taterTVSeasonalChannels(sources), (map[string]bool{"03": true, "05": true}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got seasonal channels %v, want %v", got, want)
	}
}

func TestTaterTVSeasonalMetadata(t *testing.T) {
	tests := []struct {
		name string
		kind string
		item taterUsenetItem
		want bool
	}{
		{"known movie", "movie", taterUsenetItem{Title: "It’s a Wonderful Life"}, true},
		{"movie plot", "movie", taterUsenetItem{Title: "A Long December", Description: "Two friends reunite on Christmas, years after moving away."}, true},
		{"episode title", "episode", taterUsenetItem{Title: "S02E12 A Secret Santa!"}, true},
		{"episode filename", "episode", taterUsenetItem{Title: "S02E13", Path: "Sitcom/Season 2/Sitcom.S02E13.Christmas-Eve.mkv"}, true},
		{"episode plot", "episode", taterUsenetItem{Title: "S03E05 The Reunion", Description: "They all spend Christmas together."}, true},
		{"series name", "episode", taterUsenetItem{Title: "Christmas Town S04E04 The Ball Game", Path: "Christmas Town/Christmas Town.S04E04.The Ball Game.mkv"}, false},
		{"movie title alias only", "episode", taterUsenetItem{Title: "S01E06 Elf"}, false},
		{"generic holiday", "movie", taterUsenetItem{Title: "Summer Holiday", Description: "An adventure in July."}, false},
		{"unrelated substring", "movie", taterUsenetItem{Title: "Christmastiming"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := taterTVChristmas.matches(taterTVProgramDeckItem{Kind: tt.kind, Item: tt.item}); got != tt.want {
				t.Fatalf("matched %t, want %t", got, tt.want)
			}
		})
	}
}

func TestTaterTVSeasonalValentinesMetadata(t *testing.T) {
	tests := []struct {
		name string
		kind string
		item taterUsenetItem
		want bool
	}{
		{"romance movie", "movie", taterUsenetItem{Title: "The Reunion", Genres: []string{"Drama", "Romance"}}, true},
		{"romantic comedy", "movie", taterUsenetItem{Title: "The Reunion", Genre: "Romantic Comedy"}, true},
		{"love story movie plot", "movie", taterUsenetItem{Title: "The Reunion", Description: "The friends fall in love after years apart."}, true},
		{"Valentine episode", "episode", taterUsenetItem{Title: "S02E12 Valentine’s Day"}, true},
		{"romance episode plot", "episode", taterUsenetItem{Title: "S03E05 The Reunion", Description: "A love letter reaches the wrong person."}, true},
		{"shared series genre", "episode", taterUsenetItem{Title: "S01E10 The Ball Game", Genres: []string{"Comedy", "Romance"}}, false},
		{"character surname", "movie", taterUsenetItem{Title: "The Escape", Description: "Jill Valentine escapes the lab.", Genres: []string{"Action"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := taterTVValentines.matches(taterTVProgramDeckItem{Kind: tt.kind, Item: tt.item}); got != tt.want {
				t.Fatalf("matched %t, want %t", got, tt.want)
			}
		})
	}
}

func TestTaterTVSeasonalSchedulePreservesPlannedRowsAndChangesAtProgramBoundary(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(false)
	cfg.TaterBumpers.LiveTV = boolPtr(false)
	programs := []taterUsenetItem{}
	for _, title := range []string{"Christmas Lights", "Christmas Reunion", "Christmas Wish", "Christmas Eve", "Summer Holiday"} {
		programs = append(programs, taterUsenetItem{Title: title, Path: title + ".mkv", StreamURL: "/movie", DurationSeconds: 2 * time.Hour.Seconds()})
	}
	source := taterTVSource{SourceType: "auto", Programs: programs}
	rng := rand.New(rand.NewSource(1))
	startedAt := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	schedule := []map[string]any{{"title": "Already planned", "kind": "movie", "start": 0.0, "end": time.Hour.Seconds()}}
	original := schedule[0]
	rows, end := taterTVExtendSeasonalSchedule(cfg, source, nil, nil, schedule, rng, startedAt, time.Hour.Seconds(), (9 * time.Hour).Seconds())
	if end != (9*time.Hour).Seconds() || len(rows) != 5 || !reflect.DeepEqual(rows[0], original) {
		t.Fatalf("expected the original row and four full programs, got %d rows ending at %v", len(rows), end)
	}
	seen := map[string]bool{}
	for i := 1; i < len(rows); i++ {
		title := rowString(rows[i], "title")
		if title == "Summer Holiday" || seen[title] {
			t.Fatalf("expected a unique Christmas movie, got %q", title)
		}
		seen[title] = true
		if rowFloat(rows[i], "start") != rowFloat(rows[i-1], "end") {
			t.Fatal("programs must follow the prior row without gaps or overlaps")
		}
	}
}

func TestTaterTVSeasonalScheduleSpacesSparseEpisodeMatchesAcrossExtension(t *testing.T) {
	cfg := config.DefaultConfig(t.TempDir())
	cfg.TubeTV.CommercialsEnabled = boolPtr(false)
	cfg.TaterBumpers.LiveTV = boolPtr(false)
	var episodes []taterUsenetItem
	for _, title := range []string{"Christmas Episode", "Ball Game", "Movie Night"} {
		episodes = append(episodes, taterUsenetItem{Title: title, Path: title + ".mkv", StreamURL: "/episode", DurationSeconds: time.Hour.Seconds()})
	}
	source := taterTVSource{SourceType: "auto", Groups: []taterTVEpisodeGroup{{Title: "Series", Episodes: episodes}}}
	rng := rand.New(rand.NewSource(1))
	startedAt := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	rows, end := taterTVExtendSeasonalSchedule(cfg, source, nil, nil, nil, rng, startedAt, 0, (2 * time.Hour).Seconds())
	rows, _ = taterTVExtendSeasonalSchedule(cfg, source, nil, nil, rows, rng, startedAt, end, (5 * time.Hour).Seconds())
	if len(rows) != 5 {
		t.Fatalf("expected 5 rows, got %d", len(rows))
	}
	for i, row := range rows {
		if got, want := rowString(row, "title") == "Christmas Episode", i == 0 || i == 3; got != want {
			t.Fatalf("unexpected program at slot %d: %q", i, rowString(row, "title"))
		}
	}
}
