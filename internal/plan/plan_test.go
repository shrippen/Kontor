package plan

import (
	"errors"
	"reflect"
	"testing"
	"time"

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

// A new database counts from 1 again, the trash is the old one.
func TestTrashNames(t *testing.T) {
	step := model.Step{Kind: model.StepCopy, To: model.Place{Root: model.RootLibrary, Rel: "a/1.flac"}}
	one := ReverseStep(model.Change{ID: 1, Created: time.Unix(1000, 0)}, step)
	two := ReverseStep(model.Change{ID: 1, Created: time.Unix(2000, 0)}, step)
	if one.To == two.To || one.To.Root != model.RootTrash {
		t.Errorf("%s and %s", one.To, two.To)
	}
}

// Taking a move back twice gives the move again.
func TestReverseTwice(t *testing.T) {
	a, b := model.Place{Root: model.RootLibrary, Rel: "a"}, model.Place{Root: model.RootLibrary, Rel: "b"}
	step := model.Step{Kind: model.StepMove, From: a, To: b, FromSum: "x", ToSum: "x"}
	back := ReverseStep(model.Change{ID: 1}, step)
	back.ToSum = "x"
	got := ReverseStep(model.Change{ID: 1}, back)
	got.ToSum = "x"
	if !reflect.DeepEqual(got, step) {
		t.Errorf("got %+v, want %+v", got, step)
	}
}
