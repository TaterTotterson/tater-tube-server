package api

import (
	"math"
	"math/rand"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/TaterTotterson/tater-tube-server/internal/config"
)

const (
	taterTVHolidayRotationMinimum = 6 * time.Hour
	taterTVHolidayFeatureInterval = 3 * time.Hour
)

type taterTVHoliday struct {
	terms       []string
	movieTitles []string
	movieGenres []string
}

var (
	taterTVValentines = taterTVHoliday{
		terms: []string{
			"valentine s day", "valentines day", "valentine day", "be my valentine",
			"secret admirer", "love letter", "love letters", "love story", "love stories",
			"falls in love", "fall in love", "falling in love", "first kiss", "first date",
			"blind date", "marriage proposal",
		},
		movieGenres: []string{"romance", "romantic comedy", "romantic drama", "rom com", "romcom"},
	}
	taterTVHalloween = taterTVHoliday{
		terms: []string{"halloween", "trick or treat", "trick or treating", "all hallows eve"},
	}
	taterTVThanksgiving = taterTVHoliday{
		terms:       []string{"thanksgiving", "turkey day"},
		movieTitles: []string{"planes trains and automobiles", "home for the holidays"},
	}
	taterTVChristmas = taterTVHoliday{
		terms: []string{"christmas", "christmastime", "xmas", "santa claus", "secret santa", "yuletide"},
		movieTitles: []string{
			"home alone", "home alone 2 lost in new york", "elf", "the polar express",
			"the santa clause", "the santa clause 2", "the santa clause 3 the escape clause",
			"it s a wonderful life", "the grinch", "scrooged",
			"the holiday",
		},
	}
)

func taterTVSeasonalChannels(sources []taterTVNumberedSource) map[string]bool {
	channels := make(map[string]bool, 2)
	foundMovie, foundSeries := false, false
	for _, numbered := range sources {
		source := numbered.Source
		if source.SourceType != "auto" {
			continue
		}
		switch {
		case !foundMovie && len(source.Programs) > 0 && len(source.Groups) == 0:
			channels[numbered.Number] = true
			foundMovie = true
		case !foundSeries && len(source.Programs) == 0 && len(source.Groups) > 0:
			channels[numbered.Number] = true
			foundSeries = true
		}
		if foundMovie && foundSeries {
			break
		}
	}
	return channels
}

func taterTVHolidayAt(when time.Time) (*taterTVHoliday, time.Time) {
	date := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, when.Location())
	}
	year := when.Year()
	november := date(year, time.November, 1)
	firstThursday := (int(time.Thursday-november.Weekday()) + 7) % 7
	thanksgiving := november.AddDate(0, 0, firstThursday+21)
	december := date(year, time.December, 1)
	thanksgivingEnd := thanksgiving.AddDate(0, 0, 4)
	if december.Before(thanksgivingEnd) {
		thanksgivingEnd = december
	}
	windows := [...]struct {
		holiday    *taterTVHoliday
		start, end time.Time
	}{
		{&taterTVValentines, date(year, time.February, 1), date(year, time.March, 1)},
		{&taterTVHalloween, date(year, time.October, 1), november},
		{&taterTVThanksgiving, thanksgiving.AddDate(0, 0, -3), thanksgivingEnd},
		{&taterTVChristmas, december, date(year+1, time.January, 1)},
	}
	for _, window := range windows {
		if when.Before(window.start) {
			return nil, window.start
		}
		if when.Before(window.end) {
			return window.holiday, window.end
		}
	}
	return nil, date(year+1, time.February, 1)
}

func taterTVHolidayWords(value string) string {
	words := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	return strings.Join(words, " ")
}

func (holiday *taterTVHoliday) matches(program taterTVProgramDeckItem) bool {
	item := program.Item
	if program.Kind == "movie" && len(holiday.movieGenres) > 0 && taterTVGenresHaveAnyTerm(taterTVItemGenres(item), holiday.movieGenres) {
		return true
	}
	if taterTVHasHolidayTerm(taterTVHolidayWords(item.Description), holiday.terms) {
		return true
	}
	for _, value := range []string{item.Title, item.OriginalTitle} {
		title := taterTVHolidayWords(value)
		if program.Kind == "episode" {
			// Some episode labels include the series name before the episode number.
			if marker := localEpisodePattern.FindStringIndex(title); marker != nil {
				title = strings.TrimSpace(title[marker[1]:])
			}
		} else {
			for _, movieTitle := range holiday.movieTitles {
				if title == movieTitle {
					return true
				}
			}
		}
		if taterTVHasHolidayTerm(title, holiday.terms) {
			return true
		}
	}
	if program.Kind == "episode" {
		filename := taterTVHolidayWords(strings.TrimSuffix(filepath.Base(item.Path), filepath.Ext(item.Path)))
		if marker := localEpisodePattern.FindStringIndex(filename); marker != nil {
			return taterTVHasHolidayTerm(strings.TrimSpace(filename[marker[1]:]), holiday.terms)
		}
	}
	return false
}

func taterTVHasHolidayTerm(normalizedText string, terms []string) bool {
	if normalizedText == "" {
		return false
	}
	padded := " " + normalizedText + " "
	for _, term := range terms {
		if strings.Contains(padded, " "+term+" ") {
			return true
		}
	}
	return false
}

// Keep already planned rows and apply the calendar to each new program's
// start. Whole programs and their breaks can run past a calendar boundary.
func taterTVExtendSeasonalSchedule(cfg *config.Config, source taterTVSource, commercials []taterTVCommercialCategory, bumpers []taterTVBumperGroup, schedule []map[string]any, rng *rand.Rand, startedAt time.Time, start, minEnd float64) ([]map[string]any, float64) {
	for start < minEnd {
		programTime := startedAt.Add(time.Duration(math.Round(start * float64(time.Second))))
		holiday, boundary := taterTVHolidayAt(programTime)
		windowEnd := math.Min(minEnd, boundary.Sub(startedAt).Seconds())
		before := start
		if holiday != nil {
			schedule, start = taterTVExtendHolidayRotation(cfg, source, commercials, bumpers, schedule, rng, holiday, start, windowEnd)
		}
		if start <= before {
			added, end := taterTVBuildScheduleUntilWithBumpersAndHistory(cfg, source, commercials, bumpers, schedule, rng, start, windowEnd)
			schedule = append(schedule, added...)
			start = end
		}
		if start <= before {
			break
		}
	}
	return schedule, start
}

func taterTVExtendHolidayRotation(cfg *config.Config, source taterTVSource, commercials []taterTVCommercialCategory, bumpers []taterTVBumperGroup, schedule []map[string]any, rng *rand.Rand, holiday *taterTVHoliday, start, end float64) ([]map[string]any, float64) {
	var themed, regular []taterTVProgramDeckItem
	var themedDuration float64
	for _, program := range taterTVProgramPool(source) {
		if holiday.matches(program) {
			themed = append(themed, program)
			themedDuration += taterTVDuration(program.Item, program.Kind)
		} else {
			regular = append(regular, program)
		}
	}
	if len(themed) == 0 {
		return schedule, start
	}

	decks := taterTVNewScheduleDecks(cfg, source, commercials, bumpers)
	holidayDeck := taterTVNewProgramDeckFromPool(themed, schedule)
	var regularDeck *taterTVProgramDeck
	nextHoliday := start
	if len(regular) > 0 && (len(themed) < 4 || themedDuration < taterTVHolidayRotationMinimum.Seconds()) {
		regularDeck = taterTVNewProgramDeckFromPool(regular, schedule)
		nextHoliday = taterTVNextHolidayFeature(themed, schedule, start)
	}

	for start < end {
		deck := holidayDeck
		if regularDeck != nil && start < nextHoliday {
			deck = regularDeck
		}
		if len(deck.remaining) == 0 {
			deck.prepareCycle(rng)
		}
		program, ok := deck.next()
		if !ok {
			break
		}
		after := taterTVAppendProgram(cfg, &schedule, start, program.Item, program.Kind, decks, rng)
		if after <= start {
			break
		}
		if deck == holidayDeck {
			nextHoliday = start + taterTVHolidayFeatureInterval.Seconds()
		}
		start = taterTVAppendCommercialBreak(cfg, &schedule, after, decks, rng)
	}
	return schedule, start
}

// Sparse libraries feature a holiday program every few hours. The guide
// carries that spacing across restarts and schedule extensions.
func taterTVNextHolidayFeature(themed []taterTVProgramDeckItem, schedule []map[string]any, start float64) float64 {
	keys := make(map[string]bool, len(themed))
	for _, program := range themed {
		keys[program.Key] = true
	}
	interval := taterTVHolidayFeatureInterval.Seconds()
	for i := len(schedule) - 1; i >= 0; i-- {
		row := schedule[i]
		rowStart := rowFloat(row, "start")
		if rowStart+interval <= start {
			break
		}
		if rowFloat(row, "mediaOffset") == 0 && !taterTVIsInterstitial(rowString(row, "kind")) && keys[taterTVProgramRowKey(row)] {
			return rowStart + interval
		}
	}
	return start
}
