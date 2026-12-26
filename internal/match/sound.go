package match

import (
	"slices"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// What the sound of a file says of a track (E-16); it weighs as much as a
// matching number.
const (
	heardElsewhere = -1 // it is another track of the release
	heardNothing   = 0
	heardHere      = 1
)

// heardAs are the tracks of the release a file sounds like.
type heardAs []int

// HeardAs lists the tracks of the release the sound of the file is known as.
func HeardAs(file model.Track, release []model.ReleaseTrack) (out []int) {
	for t, track := range release {
		id := wrkit.Get(track.Tags, model.TagRecordingID)
		if id != "" && slices.Contains(file.Recordings, id) {
			out = append(out, t)
		}
	}
	return out
}

// knownBySound is HeardAs for each file, and whether that says anything.
// Nothing for a file whose title or name belongs to one track: the sound
// never speaks against that.
func knownBySound(files []model.Track, release []model.ReleaseTrack) (out []heardAs, any bool) {
	out = make([]heardAs, len(files))
	for f, file := range files {
		if len(file.Recordings) == 0 || clearlyNamed(file, release) {
			continue
		}
		out[f] = HeardAs(file, release)
		any = any || len(out[f]) > 0
	}
	return out, any
}

// clearlyNamed tells whether the title or name of the file fits one track.
func clearlyNamed(file model.Track, release []model.ReleaseTrack) bool {
	for t := range release {
		if onlyTitle(file, release, t) {
			return true
		}
	}
	return false
}

// of is what the sound says of the file being track t.
func (h heardAs) of(t int) int {
	switch {
	case len(h) == 0:
		return heardNothing
	case slices.Contains(h, t):
		return heardHere
	}
	return heardElsewhere
}

// only tells whether the sound names track t and no other.
func (h heardAs) only(t int) bool { return len(h) == 1 && h[0] == t }
