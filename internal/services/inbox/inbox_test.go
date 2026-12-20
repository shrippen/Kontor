package inbox

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
)

func track(name, disc, number string, seconds int) model.Track {
	tags := model.Tags{}
	if disc != "" {
		tags["DISCNUMBER"] = []string{disc}
	}
	if number != "" {
		tags["TRACKNUMBER"] = []string{number}
	}
	return model.Track{Place: model.Place{Rel: name}, Length: time.Duration(seconds) * time.Second, Tags: tags}
}

func names(tracks []model.Track) (out string) {
	for _, t := range tracks {
		out += t.Place.Rel + "|"
	}
	return out
}

func TestSortTracks(t *testing.T) {
	for want, tracks := range map[string][]model.Track{
		"b|c|a|":                   {track("a", "2", "1", 1), track("c", "1", "10", 1), track("b", "1", "2", 1)},
		"2 - x|10 - a|":            {track("10 - a", "", "", 1), track("2 - x", "", "", 1)},
		"CD1/1|CD1/2|CD2/1|CD2/2|": {track("CD2/1", "", "1", 1), track("CD1/2", "", "2", 1), track("CD2/2", "", "2", 1), track("CD1/1", "", "1", 1)},
	} {
		sortTracks(tracks)
		if got := names(tracks); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestCheckOrder(t *testing.T) {
	release := func(seconds ...int) (out []model.ReleaseTrack) {
		for _, s := range seconds {
			out = append(out, model.ReleaseTrack{Length: time.Duration(s) * time.Second, Tags: model.Tags{"TITLE": {"x"}}})
		}
		return out
	}
	numbered := []model.Track{track("a", "", "1", 100), track("b", "", "2", 200)}
	bare := []model.Track{track("a", "", "", 100), track("b", "", "", 200)}

	for name, c := range map[string]struct {
		tracks  []model.Track
		release []model.ReleaseTrack
		want    error
	}{
		"fits":                 {numbered, release(103, 198), nil},
		"swapped":              {numbered, release(200, 100), ErrOrder},
		"bare, lengths fit":    {bare, release(100, 200), nil},
		"bare, no lengths":     {bare, release(0, 0), ErrOrder},
		"numbered, no lengths": {numbered, release(0, 0), nil},
		"own tags":             {bare, make([]model.ReleaseTrack, 2), nil},
	} {
		if err := checkOrder(c.tracks, c.release); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
