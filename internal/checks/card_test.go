package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestQuality(t *testing.T) {
	for _, c := range []struct {
		card model.Card
		want model.Quality
	}{
		{model.Card{Codec: "flac", BitDepth: 24}, model.QualityHiRes},
		{model.Card{Codec: "alac", BitDepth: 16}, model.QualityLossless},
		{model.Card{Codec: "mpeg"}, model.QualityLossy},
		{model.Card{Codec: model.CodecMixed}, model.QualityMixed},
		{model.Card{Codec: "dsd", BitDepth: 1}, model.QualityHiRes},
		{model.Card{Codec: "tta", BitDepth: 16}, model.QualityLossless},
		{model.Card{Codec: "shorten", BitDepth: 16}, model.QualityLossless},
		{model.Card{Codec: "wma9lossless", BitDepth: 16}, model.QualityLossless},
	} {
		if got := Quality(c.card); got != c.want {
			t.Errorf("%+v: %s, want %s", c.card, got, c.want)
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
