package books

import (
	"math/rand/v2"
	"path"
	"slices"
	"testing"

	"kontor/internal/model"
)

// The number a name begins with decides, so that renaming always helps; then
// the tags, if they tell all files apart; then the name. Each folder for
// itself.
func TestInOrder(t *testing.T) {
	type file struct{ name, disc, track string }
	for name, want := range map[string][]file{
		"tracks begin anew":        {{"CD1-01.mp3", "", "1"}, {"CD1-02.mp3", "", "2"}, {"CD2-01.mp3", "", "1"}, {"CD2-02.mp3", "", "2"}},
		"renamed against the tags": {{"01 first.mp3", "", "2"}, {"02 second.mp3", "", "1"}},
		"numbers without zeros":    {{"2 b.mp3", "", ""}, {"10 a.mp3", "", ""}},
		"tags":                     {{"b.mp3", "", "1"}, {"a.mp3", "", "2"}},
		"discs":                    {{"b.mp3", "1", "1"}, {"d.mp3", "1", "2"}, {"a.mp3", "2", "1"}, {"c.mp3", "2", "2"}},
		"one number for all":       {{"1984 b.mp3", "", "1"}, {"1984 a.mp3", "", "2"}},
		"disc and track in names":  {{"1-02.mp3", "", ""}, {"1-10.mp3", "", ""}, {"2-01.mp3", "", ""}},
		"01 is 1":                  {{"01 b.mp3", "", "1"}, {"1 a.mp3", "", "2"}},
		"a tag is missing":         {{"part 2.mp3", "", "9"}, {"part 10.mp3", "", ""}},
		"each folder for itself":   {{"CD1/b.mp3", "", "1"}, {"CD1/a.mp3", "", "2"}, {"CD2/1.mp3", "", "7"}, {"CD2/2.mp3", "", "3"}, {"CD10/x.mp3", "", ""}},
	} {
		var tracks []model.Track
		for _, f := range want {
			tags := model.Tags{}
			if f.disc != "" {
				tags[model.TagDisc] = []string{f.disc}
			}
			if f.track != "" {
				tags[model.TagTrack] = []string{f.track}
			}
			tracks = append(tracks, model.Track{Place: model.Place{Rel: path.Join("Fog", f.name)}, Tags: tags})
		}
		ordered := slices.Clone(tracks)
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
		inOrder(tracks)
		for i := range ordered {
			if tracks[i].Place != ordered[i].Place {
				t.Errorf("%s: %d is %s, want %s", name, i+1, tracks[i].Place.Rel, ordered[i].Place.Rel)
			}
		}
	}
}
