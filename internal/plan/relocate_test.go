package plan

import (
	"errors"
	"testing"

	"kontor/internal/model"
)

func TestRelocate(t *testing.T) {
	files := []Shift{{From: "Ann/Fog/1.flac", To: "Ann/New/01.flac", Sum: "1"}, {From: "Ann/artist.jpg", To: "Anne/artist.jpg", Sum: "2"}}
	got, err := Relocate("Fog", "Ann/Fog", "Ann/New", files)
	if err != nil || got.Kind != model.ChangeMove || got.Folder != "Ann/New" || got.Replaces != "Ann/Fog" || len(got.Steps) != 2 || !got.Moves() {
		t.Fatalf("%+v %v", got, err)
	}

	for name, c := range map[string]struct {
		from, to string
		files    []Shift
	}{
		"into itself": {"Ann/Fog", "Ann/Fog/New", files},
		"nothing":     {"Ann/Fog", "Ann/New", nil},
		"the library": {".", "Ann/New", files},
		"outside":     {"Ann/Fog", "../New", files},
		"no new name": {"Ann/Fog", "Ann/Fog", []Shift{{From: "Ann/Fog/a", To: "Ann/Fog/a"}}},
		"one name":    {"Ann/Fog", "Ann/New", []Shift{{From: "Ann/Fog/a", To: "Ann/New/a"}, {From: "Ann/Fog/b", To: "Ann/New/A"}}},
		"half file":   {"Ann/Fog", "Ann/New", []Shift{{From: "Ann/Fog/" + model.OwnPrefix + "x", To: "Ann/New/x"}}},
		"file leaves": {"Ann/Fog", "Ann/New", []Shift{{From: "Ann/Fog/a", To: "../a"}}},
	} {
		if _, err := Relocate("Fog", c.from, c.to, c.files); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
