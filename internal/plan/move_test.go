package plan

import (
	"errors"
	"testing"

	"kontor/internal/model"
)

func TestMove(t *testing.T) {
	got, err := Move(Relocation{Title: "Fog", From: "Ann/[Fog]", To: "Ann/Fog", M4B: "x.m4b", Name: "Fog.m4b",
		Held: []Held{{Name: "x.m4b", Sum: "1"}, {Name: "CD1/x.m4b.txt", Sum: "2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if from, to := got.Route(); !got.Moves() || from != "Ann/[Fog]" || to != "Ann/Fog" {
		t.Errorf("%+v", got)
	}
	for i, want := range []string{"Ann/Fog/Fog.m4b", "Ann/Fog/CD1/x.m4b.txt"} {
		if got.Steps[i].To.Rel != want || got.Steps[i].FromSum == "" {
			t.Errorf("%+v, want %s", got.Steps[i], want)
		}
	}
	checkBack(t, got)
}

func checkBack(t *testing.T, got model.Change) {
	t.Helper()
	back := Reverse(got)
	if from, to := back.Route(); from != "Ann/Fog" || to != "Ann/[Fog]" {
		t.Error(from, to)
	}
	if !back.Moves() || back.Folder != got.Folder || back.Replaces != got.Replaces || back.Steps[1].To != got.Steps[0].From {
		t.Errorf("%+v", back)
	}
	if (model.Change{Folder: "A", Steps: got.Steps}).Moves() || (model.Change{Replaces: "A"}).Moves() {
		t.Error("no move of a folder")
	}
}

func TestMoveRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		book Relocation
		want error
	}{
		"same folder":       {Relocation{From: "A/B", To: "A/B/"}, errPlace},
		"only another name": {Relocation{From: "A/B", To: "A/B", Held: []Held{{Name: "x.m4b"}}, M4B: "x.m4b", Name: "B.m4b"}, errPlace},
		"half written":      {Relocation{From: "A/B", To: "A/C", Held: []Held{{Name: "x.m4b"}, {Name: "CD1/" + model.OwnPrefix + "x.m4b"}}}, errHalf},
		"into itself":       {Relocation{From: "A", To: "A/B"}, ErrPlan},
		"the library":       {Relocation{From: ".", To: "A"}, ErrPlan},
		"to the library":    {Relocation{From: "A", To: "."}, ErrPlan},
		"out of it":         {Relocation{From: "A", To: "../B"}, ErrPlan},
		"empty":             {Relocation{From: "A", To: "B", Held: []Held{}}, ErrPlan},
		"a file out of it":  {Relocation{From: "A", To: "B", Held: []Held{{Name: "../x"}}}, ErrPlan},
		"one place for two": {Relocation{From: "A", To: "B", M4B: "x.m4b", Name: "Fog.m4b", Held: []Held{{Name: "fog.m4b"}, {Name: "x.m4b"}}}, ErrPlan},
		"into the old":      {Relocation{From: "A/x", To: "A", Held: []Held{{Name: "x/1.mp3"}}}, ErrPlan},
		"the old is a file": {Relocation{From: "A/x", To: "A", Held: []Held{{Name: "x"}}}, ErrPlan},
		"no such m4b":       {Relocation{From: "A", To: "B", M4B: "y.m4b", Name: "Fog.m4b", Held: []Held{{Name: "x.m4b"}}}, ErrPlan},
		"other kind":        {Relocation{From: "A", To: "B", M4B: "x.m4b", Name: "Fog", Held: []Held{{Name: "x.m4b"}}}, ErrPlan},
	} {
		if c.book.Held == nil {
			c.book.Held = []Held{{Name: "1.mp3"}}
		}
		if got, err := Move(c.book); !errors.Is(err, c.want) {
			t.Errorf("%s: %+v %v, want %v", name, got, err, c.want)
		}
	}
}
