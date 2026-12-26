package plan_test

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

func library(rel string) model.Place { return model.Place{Root: model.RootLibrary, Rel: rel} }

// The old pictures go to the trash before the new ones are written, tracks are
// kept there before they are written anew without pictures.
func TestSwap(t *testing.T) {
	old := plan.Kept{Place: library("A/cover.jpg"), Sum: model.ContentSum("old")}
	change, err := plan.Swap(plan.Pictures{
		Title: "A", Folder: "A", Old: []plan.Kept{old},
		New:   []plan.Picture{{Place: library("A/cover.jpg"), Content: "new"}},
		Strip: []plan.Kept{{Place: library("A/1.flac"), Sum: "s"}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if change.Kind != model.ChangePicture || len(change.Steps) != 4 {
		t.Fatalf("%s with %d steps", change.Kind, len(change.Steps))
	}
	steps := change.Steps
	if steps[0].Kind != model.StepMove || steps[0].To.Root != model.RootTrash || steps[1].Kind != model.StepWrite {
		t.Errorf("the old picture does not go first: %+v", steps[:2])
	}
	if steps[2].Kind != model.StepMove || steps[2].To.Root != model.RootTrash {
		t.Errorf("the track is not kept: %+v", steps[2])
	}
	if last := steps[3]; last.Kind != model.StepCopy || last.From != steps[2].To || last.To != library("A/1.flac") || last.Images != model.ImagesDrop {
		t.Errorf("the track is not written without pictures: %+v", last)
	}
}

// A picture that lies there is left alone.
func TestSwapSame(t *testing.T) {
	_, err := plan.Swap(plan.Pictures{
		Old: []plan.Kept{{Place: library("A/cover.jpg"), Sum: model.ContentSum("x")}},
		New: []plan.Picture{{Place: library("A/cover.jpg"), Content: "x"}},
	}, time.Now())
	if !errors.Is(err, plan.ErrSame) {
		t.Errorf("%v", err)
	}
}
