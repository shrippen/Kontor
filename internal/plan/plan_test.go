package plan

import (
	"errors"
	"reflect"
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func TestDiff(t *testing.T) {
	now := model.Tags{"TITLE": {"a"}, "YEAR": {"1999"}, "COMMENT": {"mine"}, "LABEL": {"x"}, "ALBUM": {"same"}}
	want := model.Tags{"TITLE": {"b"}, "DATE": {"2000"}, "LABEL": nil, "BARCODE": nil, "ALBUM": {"same"}}

	before, after := Diff(now, want)
	if !reflect.DeepEqual(before, model.Tags{"TITLE": {"a"}, "DATE": nil, "YEAR": {"1999"}, "LABEL": {"x"}}) {
		t.Errorf("before %v", before)
	}
	if !reflect.DeepEqual(after, model.Tags{"TITLE": {"b"}, "DATE": {"2000"}, "YEAR": nil, "LABEL": nil}) {
		t.Errorf("after %v", after)
	}
	if got := Merge(now, want); !reflect.DeepEqual(got, model.Tags{"TITLE": {"b"}, "DATE": {"2000"}, "COMMENT": {"mine"}, "ALBUM": {"same"}}) {
		t.Errorf("merged %v", got)
	}
}

func TestTagRules(t *testing.T) {
	rules, err := NewTagRules(settings.Tags{Keep: []string{"genre", "LABEL"}, Ignore: []string{"GENRES"}, Remove: []string{"comment"}})
	if err != nil {
		t.Fatal(err)
	}
	now := model.Tags{"GENRE": {"Synthpop", "Pop"}, "COMMENT": {"ripped by"}}
	proposal := model.Tags{"GENRE": {"pop"}, "GENRES": {"pop", "rock"}, "LABEL": {"EMI"}, "TITLE": {"x"}}

	want := model.Tags{"LABEL": {"EMI"}, "TITLE": {"x"}, "COMMENT": nil}
	if got := rules.Wish(now, proposal); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if len(proposal) != 4 {
		t.Error("the proposal itself changed")
	}
	if _, err := NewTagRules(settings.Tags{Keep: []string{"YEAR"}, Remove: []string{"DATE"}}); err == nil {
		t.Error("one tag in two lists")
	}
}

func TestImportRefuses(t *testing.T) {
	for name, paths := range map[string][]string{
		"nothing":     {},
		"two folders": {"A/B/1.flac", "A/C/2.flac"},
		"same file":   {"A/B/Song.flac", "A/B/song.flac"},
	} {
		var wishes []Wish
		for _, path := range paths {
			wishes = append(wishes, Wish{Path: path})
		}
		if _, err := Import("x", wishes); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Taking a step back twice gives the step again, for what is not a copy.
func TestReverseTwice(t *testing.T) {
	a, b := model.Place{Root: model.RootLibrary, Rel: "a"}, model.Place{Root: model.RootLibrary, Rel: "b"}
	for _, step := range []model.Step{
		{Kind: model.StepMove, From: a, To: b, Before: model.Tags{"TITLE": {"x"}}},
		{Kind: model.StepTags, From: a, To: a, Before: model.Tags{"TITLE": {"x"}}, After: model.Tags{"TITLE": {"y"}}},
	} {
		if got := ReverseStep(1, ReverseStep(1, step)); !reflect.DeepEqual(got, step) {
			t.Errorf("got %+v, want %+v", got, step)
		}
	}
}
