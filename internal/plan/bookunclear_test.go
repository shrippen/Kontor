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

// The tags that can speak of a series or a part of it.
var (
	namingTags = []string{"SERIES", "TVSHOW", "MVNM", "GROUPING"}
	numberTags = []string{"SERIES-PART", "TVEPISODEID", "MVIN", "PART"}
)

// choices are what one tag may say: nothing, the same as the others, something else.
func choices(same, other string) []string { return []string{"", same, other} }

// every is each way the series and part tags of a file may be filled.
func every() []model.Tags {
	out := []model.Tags{{"ALBUM": {"Fog"}}}
	for _, name := range slices.Concat(namingTags, numberTags) {
		values := choices("Saga", "All Books")
		if slices.Contains(numberTags, name) {
			values = choices("1", "7")
		}
		var more []model.Tags
		for _, tags := range out {
			for _, value := range values {
				next := maps.Clone(tags)
				if value != "" {
					next[name] = []string{value}
				}
				more = append(more, next)
			}
		}
		out = more
	}
	return out
}

// said are the names and parts the tags of these files speak of.
func said(files ...model.Tags) (names, parts map[string]bool) {
	names, parts = map[string]bool{}, map[string]bool{}
	for _, tags := range files {
		for _, tag := range namingTags {
			for _, value := range tags[tag] {
				names[value] = true
			}
		}
		for _, tag := range numberTags {
			for _, value := range tags[tag] {
				parts[value] = true
			}
		}
	}
	return names, parts
}

// check asks for another series and part: either that is refused and no series or
// part tag is touched, or the files read as wished and none of them said anything else.
func check(t *testing.T, files ...model.Tags) (locked bool) {
	t.Helper()
	var tracks []plan.Wish
	for i, tags := range files {
		place := model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/" + string(rune('a'+i)) + ".m4b"}
		tracks = append(tracks, plan.Wish{Track: model.Track{Place: place, Tags: tags}, Sum: "sum"})
	}
	was := plan.ReadBook(files[0])
	now := was
	now.Series, now.Language = series("New", "2"), "german"
	edit := plan.BookEditing{Folder: "Ann/Fog", Was: was, Now: now, Tracks: tracks}

	locked = plan.SeriesUnclear(files)
	got, err := plan.EditBook(edit, time.Time{})
	if locked {
		if !errors.Is(err, plan.ErrSeriesUnclear) {
			t.Fatalf("%v: locked, but %v", files, err)
		}
		edit.Now.Series = was.Series
		if got, err = plan.EditBook(edit, time.Time{}); err != nil {
			t.Fatalf("%v: the language alone: %v", files, err)
		}
	}
	if err != nil {
		t.Fatalf("%v: %v", files, err)
	}

	after := writtenTags(t, locked, files, got)
	if !locked {
		asWished(t, files, tracks, after, now)
	}
	return locked
}

// writtenTags are the tags a change writes, by file; of a locked book none of
// series or part.
func writtenTags(t *testing.T, locked bool, files []model.Tags, got model.Change) map[string]model.Tags {
	t.Helper()
	after := map[string]model.Tags{}
	for _, step := range got.Steps {
		if step.Kind != model.StepCopy {
			continue
		}
		for tag := range step.After {
			if locked && slices.Contains(slices.Concat(namingTags, numberTags), tag) {
				t.Fatalf("%v: locked, but %s is written", files, tag)
			}
		}
		after[step.To.Rel] = step.After
	}
	return after
}

// asWished makes sure all files read as wished and none said anything else.
func asWished(t *testing.T, files []model.Tags, tracks []plan.Wish, after map[string]model.Tags, now model.Book) {
	t.Helper()
	names, parts := said(files...)
	if len(names) > 1 || len(parts) > 1 || len(parts) > len(names) {
		t.Fatalf("%v: not locked, but names %v and parts %v", files, names, parts)
	}
	for i, track := range tracks {
		tags := model.Tags{}
		maps.Copy(tags, files[i])
		maps.Copy(tags, after[track.Track.Place.Rel])
		if read := plan.ReadBook(tags).Series; !slices.Equal(read, now.Series) {
			t.Fatalf("%v: reads %v", files, read)
		}
	}
}

// Series and part change only where every file names the same one, or none.
func TestEditBookSeriesRule(t *testing.T) {
	all := every()
	free := 0
	for _, tags := range all {
		if !check(t, tags) {
			free++
		}
	}
	// No name and no part, or a name with no part or one part: 1 + 30 names * (no part or one of 30).
	if free != 1+30*31 {
		t.Errorf("%d of %d are open", free, len(all))
	}

	some := []model.Tags{{}, {"SERIES": {"Saga"}}, {"SERIES": {"Saga"}, "SERIES-PART": {"1"}}, {"MVNM": {"Saga"}, "MVIN": {"1"}},
		{"SERIES": {"Saga"}, "SERIES-PART": {"7"}}, {"SERIES": {"All Books"}}, {"PART": {"1"}}}
	for _, a := range some {
		for _, b := range some {
			check(t, a, b)
		}
	}
}

// One value or several may name more than a tag each.
func TestSeriesUnclear(t *testing.T) {
	saga := model.Tags{"SERIES": {"Saga"}, "SERIES-PART": {"1"}}
	for name, c := range map[string]struct {
		files   []model.Tags
		unclear bool
	}{
		"case and form":    {[]model.Tags{{"SERIES": {"Säga"}, "MVNM": {"sa\u0308ga"}}}, false},
		"number at name":   {[]model.Tags{{"SERIES": {"Saga #1"}, "MVIN": {"1"}}}, false},
		"name twice":       {[]model.Tags{{"SERIES": {"Saga", "Saga"}}}, false},
		"semicolon":        {[]model.Tags{{"SERIES": {"Saga; All Books"}}}, true},
		"two values":       {[]model.Tags{{"SERIES": {"Saga", "All Books"}}}, true},
		"two parts":        {[]model.Tags{{"SERIES": {"Saga"}, "SERIES-PART": {"1; 7"}}}, true},
		"empty part":       {[]model.Tags{{"SERIES": {"Saga"}, "SERIES-PART": {"", "7"}}}, true},
		"other number":     {[]model.Tags{{"SERIES": {"Saga #7"}, "SERIES-PART": {"1"}}}, true},
		"part not read":    {[]model.Tags{{"SERIES": {"Saga"}, "GROUPING": {"Saga #2"}}}, true},
		"part alone":       {[]model.Tags{{"PART": {"3"}, "MVIN": {"3"}}}, true},
		"other order":      {[]model.Tags{{"SERIES": {"Saga", "All Books"}, "SERIES-PART": {"1", "7"}}, {"SERIES": {"All Books", "Saga"}, "SERIES-PART": {"7", "1"}}}, true},
		"one file without": {[]model.Tags{saga, {}}, true},
		"other parts":      {[]model.Tags{saga, {"SERIES": {"Saga"}, "SERIES-PART": {"2"}}}, true},
		"same in other":    {[]model.Tags{saga, {"MVNM": {"saga"}, "MVIN": {"1"}}}, false},
	} {
		if got := plan.SeriesUnclear(c.files); got != c.unclear {
			t.Errorf("%s: unclear %v", name, got)
		}
	}
}

func series(name, part string) []model.BookSeries {
	return []model.BookSeries{{Name: name, Part: part}}
}
