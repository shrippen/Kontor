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
		if _, err := Import("x", wishes, nil, nil, TidyOff); !errors.Is(err, ErrPlan) {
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

	change, err := Import("x", wishes, sides, nil, TidyOff)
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
		if _, err := Import("x", wishes, sides, nil, TidyOff); !errors.Is(err, ErrPlan) {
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

	change, err := Import("x", wishes, sides, written, TidyOff)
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
		if _, err := Import("x", wishes, sides, written, TidyOff); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

var shelved = []Held{{Name: "01.flac", Sum: "a"}, {Name: "cover.jpg", Sum: "b"}, {Name: "CD2/02.flac", Sum: "c"}}

func inbox(rel string) model.Place { return model.Place{Root: model.RootInbox, Rel: rel} }

// A move takes every file, subfolders too, to the same name in the other
// lane; Landing finds that folder again.
func TestShelveMove(t *testing.T) {
	to := InLane("preview/Ann - Fog", "bootleg")
	if to != inbox("bootleg/Ann - Fog") {
		t.Fatalf("lane place %s", to)
	}

	change, err := Shelve("preview/Ann - Fog", shelved, to)
	if err != nil {
		t.Fatal(err)
	}
	if change.Kind != model.ChangeShelve || change.Folder != "preview/Ann - Fog" || change.State != model.StatePlanned {
		t.Errorf("change %+v", change)
	}
	want := []model.Step{
		{Kind: model.StepMove, From: inbox("preview/Ann - Fog/01.flac"), To: inbox("bootleg/Ann - Fog/01.flac"), FromSum: "a"},
		{Kind: model.StepMove, From: inbox("preview/Ann - Fog/cover.jpg"), To: inbox("bootleg/Ann - Fog/cover.jpg"), FromSum: "b"},
		{Kind: model.StepMove, From: inbox("preview/Ann - Fog/CD2/02.flac"), To: inbox("bootleg/Ann - Fog/CD2/02.flac"), FromSum: "c"},
	}
	if !reflect.DeepEqual(change.Steps, want) {
		t.Errorf("steps %+v", change.Steps)
	}
	if got, ok := Landing(change); !ok || got != to {
		t.Errorf("landing %s, want %s", got, to)
	}
}

// A delete goes below a folder of the trash named after the time.
func TestShelveTrash(t *testing.T) {
	to := InTrash("auto/Ann - Fog", time.Date(2026, 12, 22, 3, 4, 5, 0, time.UTC))
	if want := (model.Place{Root: model.RootTrash, Rel: "20261222-030405-inbox/auto/Ann - Fog"}); to != want {
		t.Fatalf("trash place %s, want %s", to, want)
	}

	change, err := Shelve("auto/Ann - Fog", shelved, to)
	if err != nil {
		t.Fatal(err)
	}
	last := change.Steps[2]
	if want := (model.Place{Root: model.RootTrash, Rel: "20261222-030405-inbox/auto/Ann - Fog/CD2/02.flac"}); last.To != want {
		t.Errorf("last file to %s, want %s", last.To, want)
	}
	if got, ok := Landing(change); !ok || got != to {
		t.Errorf("landing %s, want %s", got, to)
	}
}

// The reverse moves every file back, last first, and has no catalogue
// folder of the library to touch.
func TestShelveReverse(t *testing.T) {
	change, err := Shelve("preview/x", shelved, InLane("preview/x", "auto"))
	if err != nil {
		t.Fatal(err)
	}
	change.ID = 7
	for i := range change.Steps {
		change.Steps[i].ToSum = change.Steps[i].FromSum
	}

	back := Reverse(change)
	if back.Kind != model.ChangeUndo || back.Undoes != 7 || back.Folder != "preview/x" || len(back.Steps) != 3 {
		t.Fatalf("reverse %+v", back)
	}
	if got, ok := Landing(back); !ok || got != inbox("preview/x") {
		t.Errorf("landing of the undo %s %v", got, ok)
	}
	for i, step := range back.Steps {
		orig := change.Steps[len(change.Steps)-1-i]
		if step.Kind != model.StepMove || step.From != orig.To || step.To != orig.From || step.FromSum != orig.FromSum {
			t.Errorf("step %d: %+v for %+v", i, step, orig)
		}
	}
}

func TestShelveRefusesNoFiles(t *testing.T) {
	if _, err := Shelve("preview/x", nil, InLane("preview/x", "auto")); !errors.Is(err, ErrPlan) {
		t.Errorf("no files: %v", err)
	}
}

// Tidying empties the comment and, with a cover file, drops the pictures;
// the other tags stay (E-18, O-8). Sides are never touched.
func TestImportTidy(t *testing.T) {
	inbox := func(rel string) model.Place { return model.Place{Root: model.RootInbox, Rel: rel} }
	track := model.Track{Place: inbox("x/1.flac"), Tags: model.Tags{"COMMENT": {"ripped by"}, "MOOD": {"calm"}, "TITLE": {"old"}}}
	wishes := []Wish{{Track: track, Sum: "t", Path: "A/B/1.flac", Tags: model.Tags{"TITLE": {"new"}}}}
	sides := []Side{{From: inbox("x/cover.jpg"), Sum: "c", Path: "A/B/cover.jpg"}}

	cases := []struct {
		name    string
		tidy    Tidy
		comment bool
		images  model.ImageAction
	}{
		{"off", TidyOff, false, model.ImagesKeep},
		{"tags", TidyTags, true, model.ImagesKeep},
		{"all", TidyAll, true, model.ImagesDrop},
	}
	for _, c := range cases {
		change, err := Import("x", wishes, sides, nil, c.tidy)
		if err != nil {
			t.Fatal(c.name, err)
		}
		checkTidied(t, c.name, change, c.comment, c.images)
	}

	// A file without a comment gets no step for it, and the wish is not changed.
	bare := []Wish{{Track: model.Track{Place: inbox("x/1.flac")}, Path: "A/B/1.flac"}}
	change, err := Import("x", bare, nil, nil, TidyTags)
	if err != nil || len(change.Steps[0].After) != 0 || bare[0].Tags != nil {
		t.Errorf("no comment: %+v %v", change.Steps[0], err)
	}
}

// checkTidied checks the track step and the side step of TestImportTidy.
func checkTidied(t *testing.T, name string, change model.Change, comment bool, images model.ImageAction) {
	t.Helper()
	step := change.Steps[0]
	_, cleared := step.After["COMMENT"]
	if cleared != comment || len(step.After["COMMENT"]) != 0 {
		t.Errorf("%s: after %v", name, step.After)
	}
	if cleared && !slices.Equal(step.Before["COMMENT"], []string{"ripped by"}) {
		t.Errorf("%s: before %v", name, step.Before)
	}
	if _, touched := step.After["MOOD"]; touched || !slices.Equal(step.After["TITLE"], []string{"new"}) {
		t.Errorf("%s: other tags: %v", name, step.After)
	}
	if step.Images != images {
		t.Errorf("%s: images %q", name, step.Images)
	}
	if side := change.Steps[1]; side.Images != model.ImagesKeep || len(side.After) != 0 {
		t.Errorf("%s: side step: %+v", name, side)
	}
}
