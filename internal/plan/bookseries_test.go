package plan_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// written are the tags of a file after what is planned for it.
func written(t *testing.T, has model.Tags, was, now model.Book) (model.Tags, error) {
	t.Helper()
	track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/a.m4b"}, Tags: has}
	got, err := plan.EditBook(plan.BookEditing{Folder: "Ann/Fog", Was: was, Now: now, Tracks: []plan.Wish{{Track: track, Sum: "sum"}}}, time.Time{})
	if err != nil {
		return nil, err
	}
	after := maps.Clone(has)
	for _, step := range got.Steps {
		if step.Kind == model.StepCopy {
			maps.Copy(after, step.After)
		}
	}
	return after, nil
}

// A text that is not the description stays.
func TestEditBookOtherTexts(t *testing.T) {
	has := model.Tags{"PODCASTDESC": {"Old."}, "DESCRIPTION": {"Another."}, "COMMENT": {"Ripped by me."}}
	was := plan.ReadBook(has)
	now := was
	now.Description = "New."
	after, err := written(t, has, was, now)
	if err != nil {
		t.Fatal(err)
	}
	for tag, want := range map[string]string{"PODCASTDESC": "New.", "DESCRIPTION": "Another.", "COMMENT": "Ripped by me."} {
		if !slices.Equal(after[tag], []string{want}) {
			t.Errorf("%s = %q, want %q", tag, after[tag], want)
		}
	}
}
