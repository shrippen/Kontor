package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestLacksLoudness(t *testing.T) {
	track := func(name, codec, problem string, tags ...string) model.Track {
		out := model.Track{Place: model.Place{Rel: "a/" + name}, Audio: model.Audio{Codec: codec}, Problem: problem, Tags: model.Tags{}}
		for _, tag := range tags {
			out.Tags[tag] = []string{"1"}
		}
		return out
	}
	for name, c := range map[string]struct {
		track model.Track
		want  bool
	}{
		"nothing":           {track("1.flac", "flac", ""), true},
		"all":               {track("1.flac", "flac", "", gainTags...), false},
		"no album value":    {track("1.flac", "flac", "", gainTags[0], gainTags[1]), true},
		"opus with its own": {track("1.opus", "opus", "", r128Tags...), false},
		"opus with others":  {track("1.opus", "opus", "", gainTags...), true},
		"cannot hold any":   {track("1.WMA", "wma", ""), false},
		"cannot be read":    {track("1.flac", "flac", "broken"), false},
	} {
		if got := lacksLoudness(c.track, WithAlbum); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
