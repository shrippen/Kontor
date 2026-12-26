package plan

import (
	"errors"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

var retireTime = time.Date(2026, 12, 25, 10, 11, 12, 0, time.UTC)

func TestRetire(t *testing.T) {
	at := func(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }
	got, err := Retire("Fog", []Held{{Name: "CD1/1.mp3", Sum: "a"}, {Name: ".nfo", Sum: "b"}}, retireTime)
	if err != nil {
		t.Fatal(err)
	}
	const trash = "20261225-101112-backup/Fog/"
	want := []model.Step{
		{Kind: model.StepMove, From: at(model.RootBackup, "Fog/CD1/1.mp3"), To: at(model.RootTrash, trash+"CD1/1.mp3"), FromSum: "a"},
		{Kind: model.StepMove, From: at(model.RootBackup, "Fog/.nfo"), To: at(model.RootTrash, trash+".nfo"), FromSum: "b"},
	}
	if got.Kind != model.ChangeShelve || got.Folder != "backup:Fog" || got.Title != "Fog" || !got.Retires() || len(got.Steps) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, step := range got.Steps {
		if step.Kind != want[i].Kind || step.From != want[i].From || step.To != want[i].To || step.FromSum != want[i].FromSum {
			t.Errorf("step %d: %+v", i, step)
		}
	}

	back := Reverse(got)
	places := []model.Place{back.Steps[0].From, back.Steps[0].To}
	if !back.Retires() || !slices.Equal(places, []model.Place{want[1].To, want[1].From}) {
		t.Errorf("back: %+v", back)
	}
}

func TestRetireLoose(t *testing.T) {
	at := func(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }
	got, err := Retire("Fog.mp3", []Held{{Sum: "a"}}, retireTime)
	if err != nil {
		t.Fatal(err)
	}
	step := got.Steps[0]
	if step.From != at(model.RootBackup, "Fog.mp3") || step.To != at(model.RootTrash, "20261225-101112-backup/Fog.mp3") {
		t.Errorf("%+v", step)
	}
}

func TestRetireRefuses(t *testing.T) {
	one := []Held{{Name: "1.mp3"}}
	for name, c := range map[string]struct {
		entry string
		held  []Held
	}{
		"backup itself":  {".", one},
		"no entry":       {"", one},
		"outside":        {"..", one},
		"deeper":         {"Fog/CD1", one},
		"absolute":       {"/Fog", one},
		"no files":       {"Fog", nil},
		"file outside":   {"Fog", []Held{{Name: "../x"}}},
		"loose and more": {"Fog", []Held{{}, {Name: "1.mp3"}}},
		"half written":   {"Fog", []Held{{Name: "CD1/.kontor-1.mp3"}}},
		"loose half":     {".kontor-1.mp3", []Held{{}}},
	} {
		if _, err := Retire(c.entry, c.held, retireTime); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
