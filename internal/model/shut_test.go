package model_test

import (
	"testing"

	"kontor/internal/model"
)

func TestShut(t *testing.T) {
	shut := model.Shut{"Ann/Fog/CD2", "M\u00fcller", "lost+found"}.Set()
	for folder, want := range map[string][2]bool{ // Holds, Touches
		"Ann/Fog/CD2":      {true, true},
		"ann/fog/cd2/x":    {true, true},
		"Ann/Fog":          {false, true},
		"Ann/Fog/CD22":     {false, false},
		"Ann/Fo":           {false, false},
		".":                {false, false},
		"Mu\u0308ller/Sea": {true, true},
	} {
		if got := [2]bool{shut.Holds(folder), shut.Touches(folder)}; got != want {
			t.Errorf("%s: %v, want %v", folder, got, want)
		}
	}
	if got := shut.By("Ann"); len(got) != 1 || got[0] != "Ann/Fog/CD2" {
		t.Error(got)
	}
}

// Rather one folder too many counts as unknown: odd bytes are all the same, and
// a letter holds its capital also where only the small one has a sign of its own.
func TestShutOtherNames(t *testing.T) {
	shut := model.Shut{"A\xff", "T\u0308x"}.Set()
	for _, folder := range []string{"a\xfe/Fog", "\u1e97x/Fog"} {
		if !shut.Holds(folder) {
			t.Errorf("%+q is not held", folder)
		}
	}
}
