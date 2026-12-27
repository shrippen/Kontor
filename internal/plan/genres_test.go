package plan

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func genred(t *testing.T, set settings.Tags) TagRules {
	t.Helper()
	rules, err := NewTagRules(set)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Genres are told without case and signs, mapped once, dropped, and left
// once each in their order.
func TestGenres(t *testing.T) {
	rules := genred(t, settings.Tags{Genres: settings.Genres{
		Map:  map[string]settings.GenreList{"Pop Rock": {"Rock"}, "Synthpop": {"Pop", "Electronic"}, "hiphop": {"Hip-Hop"}, "rock": {"Rock"}},
		Drop: []string{"Seen Live"},
	}})
	for _, c := range []struct{ in, want []string }{
		{[]string{"pop-rock", "seen live", "ROCK"}, []string{"Rock"}},
		{[]string{"Jazz", "SynthPop", "pop"}, []string{"Jazz", "Pop", "Electronic"}},
		{[]string{"Hip Hop"}, []string{"Hip-Hop"}},
		{[]string{"SEEN-LIVE"}, nil},
		{[]string{"Folk"}, []string{"Folk"}},
		{[]string{"Trip-Hop", "Trip Hop"}, []string{"Trip-Hop", "Trip Hop"}},
		{[]string{"Pop Rock; Seen Live; Folk"}, []string{"Rock", "Folk"}},
		{[]string{"Folk; Jazz"}, []string{"Folk; Jazz"}},
	} {
		got := rules.Genres(c.in)
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
		if again := rules.Genres(got); !slices.Equal(again, got) {
			t.Errorf("%q changes again: %q", got, again)
		}
	}
	if got := (TagRules{}).Genres([]string{"a", "A"}); len(got) != 2 {
		t.Errorf("without rules %q", got)
	}
}

func TestGenreRulesRefused(t *testing.T) {
	for why, set := range map[string]settings.Genres{
		"empty name in drop": {Drop: []string{" "}},
		"empty name":         {Map: map[string]settings.GenreList{"a": nil}},
		"list it in drop":    {Map: map[string]settings.GenreList{"a": {""}}},
		"in map and in drop": {Map: map[string]settings.GenreList{"a": {"b"}}, Drop: []string{"A"}},
		"twice":              {Map: map[string]settings.GenreList{"Pop Rock": {"b"}, "pop-rock": {"c"}}},
		"which is in drop":   {Map: map[string]settings.GenreList{"a": {"b"}}, Drop: []string{"b"}},
		"chain":              {Map: map[string]settings.GenreList{"a": {"b"}, "b": {"c"}}},
		"which becomes":      {Map: map[string]settings.GenreList{"a": {"b"}, "b": {"a"}}},
	} {
		if _, err := NewTagRules(settings.Tags{Genres: set}); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
}

// ignore leaves a tag alone, keep what the file has on import; an empty
// result removes, and a WMA takes one genre.
func TestRegenre(t *testing.T) {
	genres := settings.Genres{Map: map[string]settings.GenreList{"a": {"b", "c"}}, Drop: []string{"x"}}
	rules := genred(t, settings.Tags{Genres: genres})
	tags := model.Tags{"GENRE": {"x"}, "GENRES": {"a", "x"}}
	if got := rules.Regenre(tags, "1.flac"); !reflect.DeepEqual(got, model.Tags{"GENRE": {"b"}, "GENRES": {"b", "c"}}) {
		t.Errorf("got %v", got)
	}
	if got := rules.Regenre(model.Tags{"GENRE": {"x"}}, "1.flac"); !reflect.DeepEqual(got, model.Tags{"GENRE": nil}) {
		t.Errorf("none left %v", got)
	}
	if got := rules.Regenre(model.Tags{"GENRE": {"a"}}, "1.WMA"); !reflect.DeepEqual(got, model.Tags{"GENRE": {"b"}}) {
		t.Errorf("wma %v", got)
	}
	if got := rules.Regenre(model.Tags{"GENRE": {"a", "e"}}, "1.wma"); len(got) != 0 {
		t.Errorf("a wma loses e: %v", got)
	}
	if got := rules.Regenre(model.Tags{"GENRE": {"a; e"}}, "1.wma"); len(got) != 0 {
		t.Errorf("a wma loses e of one value: %v", got)
	}
	if got := rules.OfferGenres(model.Tags{"GENRE": {"a"}, "GENRES": {"x", "a", "e"}}, "1.wma"); !reflect.DeepEqual(got, model.Tags{"GENRE": {"b"}, "GENRES": {"b", "c", "e"}}) {
		t.Errorf("offered to a wma: %v", got)
	}
	if got := rules.Regenre(model.Tags{"GENRE": {"d", "e"}}, "1.wma"); len(got) != 0 {
		t.Errorf("an untouched wma %v", got)
	}
	ignored := genred(t, settings.Tags{Ignore: []string{"genre"}, Genres: genres})
	if got := ignored.Regenre(tags, "1.flac"); !reflect.DeepEqual(got, model.Tags{"GENRES": {"b", "c"}}) {
		t.Errorf("ignored %v", got)
	}

	kept := genred(t, settings.Tags{Keep: []string{"GENRE"}, Genres: genres})
	for _, c := range []struct{ now, want, will model.Tags }{
		{model.Tags{"GENRE": {"a"}}, model.Tags{}, model.Tags{}},
		{model.Tags{"GENRES": {"a"}}, model.Tags{}, model.Tags{"GENRES": {"b", "c"}}},
		{model.Tags{"GENRES": {"a"}}, model.Tags{"GENRES": {"d"}}, model.Tags{"GENRES": {"d"}}},
	} {
		kept.OwnGenres(c.now, c.want, "1.flac")
		if !reflect.DeepEqual(c.want, c.will) {
			t.Errorf("%v: %v, want %v", c.now, c.want, c.will)
		}
	}
}

// A release that proposes only what is left out leaves the genre of the file;
// the next of its list steps in, though ignore takes the list itself.
func TestOfferGenres(t *testing.T) {
	rules := genred(t, settings.Tags{Ignore: []string{"GENRES"}, Genres: settings.Genres{Drop: []string{"live"}}})
	for _, c := range []struct{ proposed, want model.Tags }{
		{model.Tags{"GENRE": {"live"}, "GENRES": {"live", "folk"}}, model.Tags{"GENRE": {"folk"}}},
		{model.Tags{"GENRE": {"live"}, "GENRES": {"live"}}, model.Tags{}},
	} {
		now := model.Tags{"GENRE": {"Jazz"}}
		want := rules.Wish(now, rules.OfferGenres(c.proposed, "1.flac"))
		rules.OwnGenres(now, want, "1.flac")
		if !reflect.DeepEqual(want, c.want) {
			t.Errorf("%v: %v, want %v", c.proposed, want, c.want)
		}
	}
}
