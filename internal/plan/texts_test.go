package plan_test

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// The old file goes away before the new is written, a .txt only after it.
func TestTexts(t *testing.T) {
	change, err := plan.Texts("Fog", "Ann/Fog",
		[]plan.TextFile{{Path: "Ann/Fog/1.lrc", Sum: "old", Content: "new"}, {Path: "Ann/Fog/2.lrc", Content: "two"}},
		[]plan.Gone{{Path: "Ann/Fog/2.txt", Sum: "t"}}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, step := range change.Steps {
		got = append(got, string(step.Kind)+" "+step.From.Rel)
	}
	want := []string{"move Ann/Fog/1.lrc", "write Ann/Fog/1.lrc", "write Ann/Fog/2.lrc", "move Ann/Fog/2.txt"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("step %d: %s, want %s", i, got[i], want[i])
		}
	}
	if change.Kind != model.ChangeText || change.Steps[3].To.Root != model.RootTrash {
		t.Errorf("%+v", change)
	}
}

func TestTextsRefuses(t *testing.T) {
	same := []plan.TextFile{{Path: "A/1.lrc", Sum: model.ContentSum("x"), Content: "x"}}
	if _, err := plan.Texts("", "A", same, nil, time.Unix(0, 0)); !errors.Is(err, plan.ErrSame) {
		t.Errorf("same text: %v", err)
	}
	other := []plan.TextFile{{Path: "B/1.lrc", Content: "x"}}
	if _, err := plan.Texts("", "A", other, nil, time.Unix(0, 0)); !errors.Is(err, plan.ErrPlan) {
		t.Errorf("another folder: %v", err)
	}
	if _, err := plan.Texts("", "A", nil, []plan.Gone{{Path: "B/1.txt"}}, time.Unix(0, 0)); !errors.Is(err, plan.ErrPlan) {
		t.Errorf("gone from another folder: %v", err)
	}
}
