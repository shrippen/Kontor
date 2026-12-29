package plan_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Only the tags of what changed are written; a field emptied takes along what
// would be read in its place.
func TestEditBookTags(t *testing.T) {
	was := model.Book{Title: "Fog", Authors: []string{"Ann"}, Date: "2020", ASIN: "B000000001", Description: "Old."}
	tags := model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "DATE": {"2020-05-01"}, "COMMENT": {"Old."}, "PODCASTDESC": {"Old."}}
	track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/a.m4b"}, Tags: tags}
	for name, c := range map[string]struct {
		change func(*model.Book)
		want   []string // the tags written
	}{
		"year":        {func(b *model.Book) { b.Date = "2021" }, []string{"DATE"}},
		"no ASIN":     {func(b *model.Book) { b.ASIN = "" }, nil},
		"no text":     {func(b *model.Book) { b.Description = "" }, []string{"COMMENT", "PODCASTDESC"}},
		"author":      {func(b *model.Book) { b.Authors = []string{"Ann Lee"} }, []string{"ALBUMARTIST", "ARTIST"}},
		"nothing new": {func(*model.Book) {}, nil},
	} {
		now := was
		c.change(&now)
		got, err := plan.EditBook(plan.BookEditing{Folder: "Ann/Fog", Was: was, Now: now,
			Tracks: []plan.Wish{{Track: track, Sum: "sum"}}}, time.Time{})
		if c.want == nil {
			if !errors.Is(err, plan.ErrSame) {
				t.Errorf("%s: %+v %v", name, got.Steps, err)
			}
			continue
		}
		if err != nil || len(got.Steps) < 2 {
			t.Fatalf("%s: %v", name, err)
		}
		// Named but unchanged tags are in the step too, see TestEditBookDropsTwins.
		step := got.Steps[1]
		changed := maps.Clone(step.After)
		maps.DeleteFunc(changed, func(name string, values []string) bool { return slices.Equal(step.Before[name], values) })
		if names := slices.Sorted(maps.Keys(changed)); !slices.Equal(names, c.want) {
			t.Errorf("%s: %q, want %q", name, names, c.want)
		}
	}
}
