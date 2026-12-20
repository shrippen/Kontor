package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestQuality(t *testing.T) {
	for want, c := range map[model.Quality]model.Card{
		model.QualityHiRes:    {Codec: "flac", BitDepth: 24},
		model.QualityLossless: {Codec: "alac", BitDepth: 16},
		model.QualityLossy:    {Codec: "mpeg"},
		model.QualityMixed:    {Codec: codecMixed},
	} {
		if got := Quality(c); got != want {
			t.Errorf("%+v: %s, want %s", c, got, want)
		}
	}
}

func TestWords(t *testing.T) {
	for want, c := range map[model.Words]model.Card{
		model.WordsSynced:       {Tracks: 10, Instrumental: 1, Lyrics: 9, Synced: 9},
		model.WordsText:         {Tracks: 10, Lyrics: 10, Synced: 3},
		model.WordsInstrumental: {Tracks: 4, Instrumental: 4},
		model.WordsPartial:      {Tracks: 10, Lyrics: 2},
		model.WordsMissing:      {Tracks: 10},
	} {
		if got := Words(c); got != want {
			t.Errorf("%+v: %s, want %s", c, got, want)
		}
	}
}
