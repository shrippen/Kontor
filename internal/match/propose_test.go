package match

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

// Only what is certain is proposed, also for more files than tracks.
func TestPropose(t *testing.T) {
	names := []string{"Harbour", "Open Sea"}
	called := func(name, title string, seconds int) model.Track { return titled(track(name, "", "", seconds), title) }
	for name, c := range map[string]struct {
		files   []model.Track
		release []model.ReleaseTrack
		want    []int
	}{
		"one too many": {
			[]model.Track{track("x", "", "", 500), called("a", "Harbour", 100), called("b", "Open Sea", 100)},
			release(names, 100, 100), []int{NoFile, 0, 1}},
		"nothing settles": {
			[]model.Track{track("a", "", "", 100), track("b", "", "", 100)},
			release(names, 100, 100), []int{NoFile, NoFile}},
		"something speaks against": {
			[]model.Track{track("a", "", "", 300), track("b", "", "", 200)},
			release(names, 100, 200), []int{NoFile, 1}},
		"heard where open": {
			[]model.Track{sounds(track("a", "", "", 100), "r2"), sounds(track("b", "", "", 100), "r1")},
			recorded(release(names, 100, 100)), []int{1, 0}},
	} {
		if got := Propose(c.files, c.release); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
