package library_test

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

func TestFind(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cards := []model.Card{
		{Folder: "b", Artist: "Beta", Title: "Fog", Year: 1994, Added: day, Quality: model.QualityLossy},
		{Folder: "a", Artist: "alpha", Title: "Sea", Year: 2001, Added: day.AddDate(0, 0, 2), Words: model.WordsMissing},
		{Folder: "c", Artist: "Gamma", Title: "Fog II", Added: day.AddDate(0, 0, 1)},
	}
	folders := func(cs []model.Card) (out []string) {
		for _, c := range cs {
			out = append(out, c.Folder)
		}
		return out
	}
	for name, c := range map[string]struct {
		q    library.Query
		want []string
	}{
		"all, newest first": {library.Query{}, []string{"a", "c", "b"}},
		"by artist":         {library.Query{Order: library.ByArtist}, []string{"a", "b", "c"}},
		"by year":           {library.Query{Order: library.ByYear}, []string{"c", "b", "a"}},
		"text":              {library.Query{Text: "fog"}, []string{"c", "b"}},
		"nineties":          {library.Query{Decade: 1990}, []string{"b"}},
		"no year":           {library.Query{Decade: library.NoYear}, []string{"c"}},
		"quality":           {library.Query{Quality: model.QualityLossy}, []string{"b"}},
		"words":             {library.Query{Words: model.WordsMissing}, []string{"a"}},
	} {
		if got := folders(library.Find(cards, c.q)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
