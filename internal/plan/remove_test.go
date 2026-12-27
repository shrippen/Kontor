package plan

import (
	"errors"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

// Every file of every folder goes to the same name in the trash, and back.
func TestRemove(t *testing.T) {
	folders := []Folder{
		{Path: "Ann/Fog/CD1", Held: []Held{{Name: "1.flac", Sum: "a"}, {Name: "Scans/back.jpg", Sum: "b"}}},
		{Path: "Ann/Fog/CD2", Held: []Held{{Name: "1.flac", Sum: "c"}}},
	}
	got, err := Remove("Fog", folders, time.Date(2026, 12, 27, 3, 4, 5, 0, time.UTC))
	if err != nil || got.Kind != model.ChangeRemove || got.Folder != "Ann/Fog/CD1" || len(got.Steps) != 3 || !got.Removes() {
		t.Fatalf("%+v %v", got, err)
	}
	want := model.Place{Root: model.RootTrash, Rel: "20261227-030405-doubled/Ann/Fog/CD1/Scans/back.jpg"}
	if got.Steps[1].To != want || got.Steps[1].FromSum != "b" {
		t.Errorf("%+v", got.Steps[1])
	}

	back := Reverse(got)
	roots := []string{"Ann/Fog/CD1", "Ann/Fog/CD2"}
	if !back.Removes() || !slices.Equal(got.Removed(), roots) || !slices.Equal(back.Removed(), roots) {
		t.Errorf("%v %v %v", back.Removes(), got.Removed(), back.Removed())
	}
	// A change that only moves lyrics to the trash is none.
	text := model.Change{Steps: []model.Step{{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: "a/1.lrc"}, To: model.Place{Root: model.RootTrash, Rel: "x-lyrics/a/1.lrc"}}}}
	if text.Removes() {
		t.Error("lyrics count as an album")
	}
}

func TestRemoveNothing(t *testing.T) {
	for _, folders := range [][]Folder{nil, {{Path: "Ann/Fog"}}, {{Path: ".", Held: []Held{{Name: "1.flac"}}}}} {
		if _, err := Remove("Fog", folders, time.Time{}); !errors.Is(err, ErrPlan) {
			t.Error(folders, err)
		}
	}
}
