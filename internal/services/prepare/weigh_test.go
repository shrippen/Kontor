package prepare

import (
	"maps"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// What the open row says of a release holds for the files that are there: not
// for tracks the folder lacks, and not by a place nothing tells.
func TestWeighUnlike(t *testing.T) {
	data, err := os.ReadFile("../../wrkit/testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := wrkit.ParseRelease(data)
	if err != nil {
		t.Fatal(err)
	}

	// file is the file of track n of the release, without the named tags.
	file := func(n int, without ...string) model.Track {
		tags := maps.Clone(release.Tracks[n].Tags)
		for _, name := range without {
			delete(tags, name)
		}
		return model.Track{Tags: tags}
	}
	bonus := file(0)
	bonus.Tags = maps.Clone(bonus.Tags)
	bonus.Tags[model.TagTitle], bonus.Tags[model.TagTrack] = []string{"Bonus"}, []string{"1"}

	for name, c := range map[string]struct {
		files []model.Track
		want  model.Unlike
	}{
		"one of two, whole":       {[]model.Track{file(0)}, model.Unlike{}},
		"the second alone":        {[]model.Track{file(1)}, model.Unlike{}},
		"one of two, no title":    {[]model.Track{file(0, model.TagTitle)}, model.Unlike{Lacking: 1, Order: true}},
		"no tags":                 {[]model.Track{{}, {}}, model.Unlike{Lacking: 2, Order: true}},
		"no tags, one of two":     {[]model.Track{{}}, model.Unlike{Lacking: 1, Order: true}},
		"one twice":               {[]model.Track{file(0), file(0)}, model.Unlike{Order: true}},
		"one more, a bonus first": {[]model.Track{bonus, file(0), file(1)}, model.Unlike{Tracks: 1, Order: true}},
		"one more, one unnamed":   {[]model.Track{file(0), file(1), file(1, model.TagTitle)}, model.Unlike{Lacking: 1, Order: true}},
	} {
		var got model.Candidate
		weigh(&got, c.files, release)
		if got.Unlike != c.want {
			t.Errorf("%s: %+v, want %+v", name, got.Unlike, c.want)
		}
	}
}
