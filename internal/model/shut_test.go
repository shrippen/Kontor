package model_test

import (
	"testing"

	"kontor/internal/model"
)

func TestShut(t *testing.T) {
	shut := model.Shut{"Ann/Fog/CD2", "M\u00fcller"}
	for folder, want := range map[string][2]bool{ // Holds, Touches
		"Ann/Fog/CD2":      {true, true},
		"ann/fog/cd2/x":    {true, true},
		"Ann/Fog":          {false, true},
		"Ann/Fog/CD22":     {false, false},
		"Ann/Fo":           {false, false},
		".":                {false, true},
		"Mu\u0308ller/Sea": {true, true},
	} {
		if got := [2]bool{shut.Holds(folder), shut.Touches(folder)}; got != want {
			t.Errorf("%s: %v, want %v", folder, got, want)
		}
	}
	if got := shut.By("Ann"); len(got) != 1 || got[0] != shut[0] {
		t.Error(got)
	}
}
