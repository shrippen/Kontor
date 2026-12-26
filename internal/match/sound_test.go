package match

import (
	"errors"
	"slices"
	"testing"

	"kontor/internal/model"
)

// recorded gives the tracks of the release the recording ids r1, r2, …
func recorded(release []model.ReleaseTrack) []model.ReleaseTrack {
	for i := range release {
		release[i].Tags[model.TagRecordingID] = []string{"r" + string(rune('1'+i))}
	}
	return release
}

// sounds is the file as heard: the recordings it is known as.
func sounds(file model.Track, recordings ...string) model.Track {
	file.Recordings = recordings
	return file
}

// The sound is a hint where number, title and length leave it open (E-16).
func TestAssignHeard(t *testing.T) {
	names := []string{"Harbour", "Open Sea", "Fog"}
	bare := func(seconds int, name string) model.Track { return track(name, "", "", seconds) }
	for name, c := range map[string]struct {
		files   []model.Track
		release []model.ReleaseTrack
		want    []int // nil: refused
	}{
		"alike lengths, both heard": {
			[]model.Track{sounds(bare(100, "a"), "r2"), sounds(bare(100, "b"), "r1")},
			recorded(release(names, 100, 100)), []int{1, 0}},
		"alike lengths, one heard": {
			[]model.Track{sounds(bare(100, "a"), "r2"), bare(100, "b")},
			recorded(release(names, 100, 100)), nil},
		"heard elsewhere than the only length": {
			[]model.Track{sounds(bare(100, "a"), "r2"), bare(200, "b")},
			recorded(release(names, 100, 200)), []int{0, 1}},
		"two lengths settle one, the sound the other two": {
			[]model.Track{sounds(bare(100, "a"), "r2"), sounds(bare(100, "b"), "r1"), bare(200, "c")},
			recorded(release(names, 100, 100, 200)), []int{1, 0, 2}},
		"a length the sound places elsewhere settles nothing": {
			[]model.Track{sounds(bare(100, "a"), "r2"), sounds(bare(100, "b"), "r1"), sounds(bare(200, "c"), "r1")},
			recorded(release(names, 100, 100, 200)), nil},
		"a recording on two tracks settles none": {
			[]model.Track{sounds(bare(100, "a"), "r1"), sounds(bare(100, "b"), "r1")},
			func() []model.ReleaseTrack {
				out := recorded(release(names, 100, 100))
				out[1].Tags[model.TagRecordingID] = []string{"r1"}
				return out
			}(), nil},
		"a recording of no track says nothing": {
			[]model.Track{sounds(bare(100, "a"), "x"), sounds(bare(200, "b"), "y")},
			recorded(release(names, 100, 200)), []int{0, 1}},
		"never against a name that fits one track": {
			[]model.Track{sounds(bare(100, "Harbour"), "r2"), sounds(bare(100, "c"), "r1"), bare(200, "d")},
			recorded(release(names, 100, 100, 200)), nil},
	} {
		got, err := Assign(c.files, c.release)
		if c.want == nil {
			if !errors.Is(err, errOrder) {
				t.Errorf("%s: %v %v, want refused", name, got, err)
			}
			continue
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}

// With a clear title one file is placed; the sound settles the other two.
func TestAssignHeardBesideTitle(t *testing.T) {
	files := []model.Track{
		sounds(titled(track("a", "", "", 100), "Harbour"), "r2"),
		sounds(track("b", "", "", 100), "r3"),
		sounds(track("c", "", "", 100), "r2"),
	}
	got, err := Assign(files, recorded(release([]string{"Harbour", "Open Sea", "Fog"}, 100, 100, 100)))
	if err != nil || !slices.Equal(got, []int{0, 2, 1}) {
		t.Errorf("%v %v", got, err)
	}
}
