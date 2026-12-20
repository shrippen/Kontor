package inbox

import (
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
