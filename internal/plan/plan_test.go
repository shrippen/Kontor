package plan

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func TestDiff(t *testing.T) {
	now := model.Tags{"TITLE": {"a"}, "YEAR": {"1999"}, "COMMENT": {"mine"}, "LABEL": {"x"}, "ALBUM": {"same"}}
	want := model.Tags{"TITLE": {"b"}, "DATE": {"2000"}, "LABEL": nil, "BARCODE": nil, "ALBUM": {"same"}}

	before, after := diff(now, want)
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
		if _, err := Import("x", wishes, nil, nil); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestImportSides(t *testing.T) {
	inbox := func(rel string) model.Place { return model.Place{Root: model.RootInbox, Rel: rel} }
	wishes := []Wish{{Track: model.Track{Place: inbox("x/1.flac")}, Sum: "t", Path: "A/B/1.flac"}}
	sides := []Side{
		{From: inbox("x/1.lrc"), Sum: "l", Path: "A/B/1.lrc"},
		{From: inbox("x/Folder.JPG"), Sum: "c", Path: "A/B/cover.jpg"},
	}

	change, err := Import("x", wishes, sides, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, step := range change.Steps {
		if step.Kind != model.StepCopy || len(step.After) != 0 {
			t.Errorf("not a plain copy: %+v", step)
		}
		got = append(got, step.To.Rel)
	}
	if want := []string{"A/B/1.flac", "A/B/1.lrc", "A/B/cover.jpg"}; !slices.Equal(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
	if step := change.Steps[2]; step.From != sides[1].From || step.FromSum != "c" {
		t.Errorf("side step: %+v", step)
	}

	// Taken back last first, each file to the trash.
	back := Reverse(change)
	if len(back.Steps) != 3 || back.Steps[0].From.Rel != "A/B/cover.jpg" || back.Steps[2].From.Rel != "A/B/1.flac" {
		t.Fatalf("reverse: %+v", back.Steps)
	}
	for _, step := range back.Steps {
		if step.Kind != model.StepMove || step.To.Root != model.RootTrash {
			t.Errorf("reverse step: %+v", step)
		}
	}
}

func TestImportRefusesSides(t *testing.T) {
	wishes := []Wish{{Path: "A/B/Song.flac"}}
	for name, sides := range map[string][]Side{
		"other folder": {{Path: "A/C/Song.lrc"}},
		"track's name": {{Path: "A/B/song.flac"}},
		"two sides":    {{Path: "A/B/cover.jpg"}, {Path: "A/B/Cover.jpg"}},
	} {
		if _, err := Import("x", wishes, sides, nil); !errors.Is(err, ErrPlan) {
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

func TestImportWritten(t *testing.T) {
	wishes := []Wish{{Track: model.Track{Place: model.Place{Root: model.RootInbox, Rel: "x/1.flac"}}, Sum: "t", Path: "A/B/1.flac"}}
	sides := []Side{{Path: "A/B/cover.jpg"}}
	written := []Written{{Path: "A/B/1.lrc", Content: "[00:01.00]hi"}}

	change, err := Import("x", wishes, sides, written)
	if err != nil {
		t.Fatal(err)
	}
	var got []model.StepKind
	for _, step := range change.Steps {
		got = append(got, step.Kind)
	}
	if want := []model.StepKind{model.StepCopy, model.StepCopy, model.StepWrite}; !slices.Equal(got, want) {
		t.Fatalf("kinds %v, want %v", got, want)
	}
	step := change.Steps[2]
	if step.From != step.To || step.To.Root != model.RootLibrary || step.To.Rel != "A/B/1.lrc" ||
		step.Content != "[00:01.00]hi" || step.FromSum != model.ContentSum(step.Content) {
		t.Errorf("write step: %+v", step)
	}

	// The written file goes to the trash like a copy, last step first.
	back := Reverse(change)
	if first := back.Steps[0]; first.Kind != model.StepMove || first.From != step.To || first.To.Root != model.RootTrash {
		t.Errorf("reverse: %+v", first)
	}
}

func TestImportRefusesWritten(t *testing.T) {
	wishes := []Wish{{Path: "A/B/Song.flac"}}
	sides := []Side{{Path: "A/B/Song.lrc"}}
	for name, written := range map[string][]Written{
		"other folder": {{Path: "A/C/Song.lrc"}},
		"side's name":  {{Path: "A/B/song.LRC"}},
		"track's name": {{Path: "A/B/song.flac"}},
		"two files":    {{Path: "A/B/a.lrc"}, {Path: "A/B/A.lrc"}},
	} {
		if _, err := Import("x", wishes, sides, written); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
