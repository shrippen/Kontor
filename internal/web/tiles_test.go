package web

import (
	"slices"
	"testing"

	"kontor/internal/model"
	healthsrv "kontor/internal/services/health"
	"kontor/internal/services/menu"
	"kontor/internal/services/watch"
)

// The tiles say in a sentence what the numbers of the menu stand for.
func TestTiles(t *testing.T) {
	for _, c := range []struct {
		inbox, news, upkeep model.Count
		want                []string
	}{
		{want: []string{"Alles einsortiert.", "Gerade nichts Neues.", "Alles in Ordnung."}},
		{model.Count{All: 6, Ready: 2, Working: 1}, model.Count{All: 4, Latest: "Vignettes"}, model.Count{All: 45, Misplaced: 5, Coverless: 9},
			[]string{"2 bereit, 1 in Arbeit, 3 brauchen dich", "zuletzt „Vignettes“", "5 im falschen Ordner, 9 ohne Cover"}},
		{model.Count{All: 1}, model.Count{All: 1, Latest: "One"}, model.Count{All: 3},
			[]string{"1 braucht dich", "zuletzt „One“", "Sieh nach, was auffällt."}},
		{model.Count{All: 1200, Ready: 1200}, model.Count{}, model.Count{All: 1, Coverless: 1},
			[]string{"1.200 bereit", "Gerade nichts Neues.", "1 ohne Cover"}},
	} {
		tiles := view{Lang: "de", Menu: menu.Counts{Inbox: c.inbox, News: c.news, Upkeep: c.upkeep}}.Tiles(verdict{}, watch.Doubt{})
		var says []string
		var counts []int
		for _, one := range tiles {
			says, counts = append(says, one.Say), append(counts, one.Count)
		}
		if !slices.Equal(says, c.want) || !slices.Equal(counts, []int{c.inbox.All, c.news.All, c.upkeep.All}) {
			t.Errorf("%q %v, want %q", says, counts, c.want)
		}
	}
}

// What went wrong is said also where there is something to tidy up.
func TestTileWrongToo(t *testing.T) {
	const wrong = "Etwas hat nicht geklappt."
	for want, c := range map[string]model.Count{
		wrong:                   {},
		wrong + " 1 ohne Cover": {All: 1, Coverless: 1},
		wrong + " 5 im falschen Ordner, 9 ohne Cover": {All: 45, Misplaced: 5, Coverless: 9},
		wrong + " Sieh nach, was auffällt.":           {All: 3},
	} {
		state := verdict{Verdict: healthsrv.Verdict{Troubles: healthsrv.Troubles{NotOver: model.NotOver{Count: 1, Oldest: 1}}}}
		tiles := view{Lang: "de", Menu: menu.Counts{Upkeep: c}}.Tiles(state, watch.Doubt{})
		if got := tiles[len(tiles)-1].Say; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A date says as much as is known, as people write it.
func TestDay(t *testing.T) {
	for date, want := range map[string]string{"2026-12-03": "03.12.2026", "2026-12": "12.2026", "2026": "2026", "": ""} {
		if got := day("de", date); got != want {
			t.Errorf("%q is %q, want %q", date, got, want)
		}
	}
	if got := day("en", "2026-12-03"); got != "2026-12-03" {
		t.Errorf("in English %q", got)
	}
}

// Formats have the names people know, not those of the decoder.
func TestFormatName(t *testing.T) {
	for codec, want := range map[string]string{"mpeg": "MP3", "mp3": "MP3", "flac": "FLAC", "aac": "AAC", "opus": "Opus", "vorbis": "Ogg Vorbis",
		"wma2": "WMA 2", "m4b": "M4B", model.CodecMixed: "Gemischt", "": "unbekannt"} {
		if got := formatName("de", codec); got != want {
			t.Errorf("%q is %q, want %q", codec, got, want)
		}
	}
}
