package model

import "testing"

// An entry counts once in all, and once for each group of its hints.
func TestCountHints(t *testing.T) {
	music := CountHints(map[string][]HintKind{
		"Ann/Fog": {HintFolder, HintCover, HintYear},
		"Ann/Sea": {HintCase, HintRule},
		"Bo/Tide": {HintYear},
	})
	if want := (Count{All: 3, Misplaced: 2, Coverless: 1}); music != want {
		t.Errorf("music: %+v, want %+v", music, want)
	}
	books := CountHints(map[string][]HintKind{"Cy/Dune": {BookHintFolder, BookHintCover}})
	if want := (Count{All: 4, Misplaced: 3, Coverless: 2}); music.Plus(books) != want {
		t.Errorf("both: %+v, want %+v", music.Plus(books), want)
	}
}
