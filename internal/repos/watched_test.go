package repos_test

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// Dates returns the groups asked for alone, not those of the whole table.
func TestDatesOfAsked(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	watched := repos.NewWatched(d)

	// Two lists date "a" and "b" differently and "same" alike; one no longer
	// watched dates "a" otherwise.
	for id, groups := range map[string][]model.ReleaseGroup{
		"artist": {{ID: "a"}, {ID: "b", FirstDate: "2025"}, {ID: "same", FirstDate: "2024"}},
		"label":  {{ID: "a", FirstDate: "2026"}, {ID: "b", FirstDate: "2025-03"}, {ID: "same", FirstDate: "2024"}},
		"gone":   {{ID: "a", FirstDate: "1999"}},
	} {
		if err := watched.Add(model.Watched{ID: id, Kind: model.WatchArtist, Name: id}); err != nil {
			t.Fatal(err)
		}
		if err := watched.SetGroups(id, groups, model.ListWhole, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := watched.Remove("gone"); err != nil {
		t.Fatal(err)
	}

	many := []string{"a", "b", "same"}
	for i := range 50_000 {
		many = append(many, fmt.Sprint("unknown ", i))
	}
	a, b := []string{"2026"}, []string{"2025", "2025-03"}
	for name, c := range map[string]struct {
		asked []string
		want  map[string][]string
	}{
		"none":        {nil, nil},
		"empty":       {[]string{}, nil},
		"one":         {[]string{"a"}, map[string][]string{"a": a}},
		"one twice":   {[]string{"b", "b"}, map[string][]string{"b": b}},
		"dated alike": {[]string{"same"}, nil},
		"unknown":     {[]string{"x"}, nil},
		"50,000":      {many, map[string][]string{"a": a, "b": b}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := watched.Dates(c.asked)
			if err != nil {
				t.Fatal(err)
			}
			for _, dates := range got {
				slices.Sort(dates)
			}
			if !maps.EqualFunc(got, c.want, slices.Equal) {
				t.Errorf("dates %v, want %v", got, c.want)
			}
		})
	}
}
