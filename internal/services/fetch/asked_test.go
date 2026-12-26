package fetch_test

import (
	"slices"
	"testing"

	"kontor/internal/services/fetch"
)

// What the owner types has no blank left at an end, also where an invisible
// sign stood outside it.
func TestAskedTrimmed(t *testing.T) {
	r := newRig(t, "one")
	r.start("", fetch.Fetching)

	check(t, r.s.Search("\ufeff Ann", "Fog \u200b"))
	if got := r.view().Search; got.Artist != "Ann" || got.Title != "Fog" {
		t.Errorf("search: %q %q", got.Artist, got.Title)
	}

	_, err := r.s.Queue("\ufeff Ann", "Fog \u200b", "")
	check(t, err)
	v := r.view()
	if got := slices.Concat(v.Queue, v.Held, v.Past)[0]; got.Artist != "Ann" || got.Title != "Fog" {
		t.Errorf("queue: %q %q", got.Artist, got.Title)
	}
}
