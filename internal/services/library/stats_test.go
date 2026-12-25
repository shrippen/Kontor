package library_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

func TestStatsEmpty(t *testing.T) {
	got := library.Stats(nil, time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC))
	if got.Albums != 0 || got.Tracks != 0 || got.Undated != 0 || len(got.Formats)+len(got.Decades)+len(got.Genres) != 0 {
		t.Errorf("counted nothing as %+v", got)
	}
	// 24 months, also from the 31st.
	if len(got.Months) != 24 || got.Months[0].Name != "2024-04" || got.Months[22].Name != "2026-02" || got.Months[23].Name != "2026-03" {
		t.Errorf("months: %v", got.Months)
	}
}

func TestStats(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }
	got := library.Stats([]model.Card{
		{Codec: "flac", Year: 1994, Tracks: 2, Length: time.Minute, Genre: "Rock; Pop; Rock", Added: day(2026, 3, 1)},
		{Codec: "flac", Tracks: 3, Length: time.Hour, Genre: "Rock"}, // no year, no date
		{Codec: "mpeg", Year: 2001, Genre: "rock; Rock", Added: day(2024, 4, 1)},
		{Codec: "mpeg", Year: 1999, Added: day(2024, 3, 31)}, // too old for the months
		{Codec: "flac", Year: 1990, Added: day(2026, 3, 20)},
	}, day(2026, 3, 31))

	if got.Albums != 5 || got.Tracks != 5 || got.Length != time.Hour+time.Minute || got.Undated != 1 {
		t.Errorf("totals: %+v", got)
	}
	for what, c := range map[string]struct{ got, want []library.Tally }{
		"formats": {got.Formats, []library.Tally{{"flac", 3}, {"mpeg", 2}}},
		"decades": {got.Decades, []library.Tally{{"1990", 3}, {"2000", 1}, {"-1", 1}}},
		"genres":  {got.Genres, []library.Tally{{"Rock", 3}, {"Pop", 1}}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %v, want %v", what, c.got, c.want)
		}
	}
	if got.Months[0].Count != 1 || got.Months[23].Count != 2 {
		t.Errorf("months: %v", got.Months)
	}
}

// The most frequent genre comes first, equal ones by name; none is dropped.
func TestStatsGenreOrder(t *testing.T) {
	var cards []model.Card
	for i := range 20 {
		cards = append(cards, model.Card{Genre: fmt.Sprintf("G%02d; Zulu", i)})
	}
	got := library.Stats(cards, time.Now()).Genres
	if len(got) != 21 || got[0] != (library.Tally{"Zulu", 20}) || got[1].Name != "G00" || got[20].Name != "G19" {
		t.Errorf("genres: %v", got)
	}
}
