package checks

import (
	"fmt"
	"testing"

	"kontor/internal/model"
)

func TestTogether(t *testing.T) {
	got := Together([]string{"Ann/Fog/CD2", "Ann/Fog/CD1", "Ann/Sea (Disc 1)", "Ann/Sea (Disc 2)", "Ann/Tide", "Ann/Tide/Bonus",
		"Bo/Rain/CD1", "Bo/Rain/Extra", "CD1", "CD2"})
	want := "[{[Ann/Fog/CD1 Ann/Fog/CD2] false} {[Ann/Sea (Disc 1) Ann/Sea (Disc 2)] false} {[Ann/Tide Ann/Tide/Bonus] false}" +
		" {[Bo/Rain/CD1] true} {[Bo/Rain/Extra] false} {[CD1] false} {[CD2] false}]"
	if fmt.Sprint(got) != want {
		t.Errorf("%v", got)
	}
}

func TestWhole(t *testing.T) {
	part := func(folder, album string, tags ...string) model.Entry {
		track := model.TrackRow{Track: model.Track{Tags: model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}}}}
		for i := 0; i+1 < len(tags); i += 2 {
			track.Tags[tags[i]] = []string{tags[i+1]}
		}
		return model.Entry{Album: model.Album{Folder: folder}, Tracks: []model.TrackRow{track}}
	}
	for name, c := range map[string]struct {
		parts []model.Entry
		want  Doubt
	}{
		"one folder":        {[]model.Entry{part("Ann/Fog", "Fog")}, NoDoubt},
		"two discs":         {[]model.Entry{part("Ann/Fog/CD1", "Fog"), part("Ann/Fog/CD2", "Fog (Disc 2)")}, NoDoubt},
		"one release":       {[]model.Entry{part("x/CD1", "a", "MUSICBRAINZ_ALBUMID", "1"), part("x/CD2", "b", "MUSICBRAINZ_ALBUMID", "1")}, NoDoubt},
		"two releases":      {[]model.Entry{part("x/CD1", "a", "MUSICBRAINZ_ALBUMID", "1"), part("x/CD2", "a", "MUSICBRAINZ_ALBUMID", "2")}, DoubtUnclear},
		"two names":         {[]model.Entry{part("x/CD1", "Fog"), part("x/CD2", "Sea")}, DoubtUnclear},
		"a number twice":    {[]model.Entry{part("x/CD1", "Fog", "DISCNUMBER", "1"), part("x/CD2", "Fog", "DISCNUMBER", "1")}, DoubtUnclear},
		"a gap":             {[]model.Entry{part("x/CD1", "Fog"), part("x/CD3", "Fog")}, DoubtMissing},
		"a total":           {[]model.Entry{part("Ann/Fog", "Fog", "DISCNUMBER", "1/2")}, DoubtMissing},
		"the second alone":  {[]model.Entry{part("Ann/Fog", "Fog", "DISCNUMBER", "2")}, DoubtMissing},
		"a disc alone":      {[]model.Entry{part("Ann/Fog (Disc 1)", "Fog")}, DoubtMissing},
		"the only disc":     {[]model.Entry{part("Ann/Fog/CD1", "Fog", "DISCTOTAL", "1")}, NoDoubt},
		"all in one folder": {[]model.Entry{part("Ann/Fog", "Fog", "DISCNUMBER", "1", "DISCTOTAL", "1")}, NoDoubt},
	} {
		if got := Whole(c.parts); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
