package checks

import (
	"reflect"
	"testing"

	"kontor/internal/model"
)

func tagged(pairs ...string) model.Tags {
	tags := model.Tags{}
	for i := 0; i+1 < len(pairs); i += 2 {
		tags[pairs[i]] = []string{pairs[i+1]}
	}
	return tags
}

// Tracks are found by their ID, else by their place; the same change of
// several is one; what only one side has is none, a track gone is.
func TestRevised(t *testing.T) {
	row := func(pairs ...string) model.TrackRow {
		tags := tagged(append(pairs, "ALBUM", "Fog", "LABEL", "Sea")...)
		return model.TrackRow{Title: tags["TITLE"][0], Track: model.Track{Tags: tags}}
	}
	release := model.Release{Tracks: []model.ReleaseTrack{
		{Tags: tagged("ALBUM", "The Fog", "BARCODE", "1", "TITLE", "Zwei", "ARTIST", "久石譲", "TRACKNUMBER", "1", tagReleaseTrackID, "two")},
		{Tags: tagged("TITLE", "One", "ARTIST", "久石譲", "TRACKNUMBER", "2", "DISCNUMBER", "1", tagReleaseTrackID, "one")},
		{Tags: tagged("TITLE", "Three", "ARTIST", "Bo", "TRACKNUMBER", "1", "DISCNUMBER", "2")},
	}}
	got := Revised([]model.TrackRow{
		row("TITLE", "One", "ARTIST", "Joe", "TRACKNUMBER", "1", "DISCNUMBER", "1", tagReleaseTrackID, "one"),
		row("TITLE", "Two", "ARTIST", "Joe", "TRACKNUMBER", "2", "DISCNUMBER", "1", tagReleaseTrackID, "two"),
		row("TITLE", "Three", "ARTIST", "Bo", "TRACKNUMBER", "1", "DISCNUMBER", "2"),
		row("TITLE", "Four", "TRACKNUMBER", "9", "DISCNUMBER", "2", tagReleaseTrackID, "gone"),
	}, release)
	want := []model.Revision{
		{Tag: "ALBUM", Is: "Fog", Now: "The Fog"},
		{Tracks: []string{"1-1", "1-2"}, Tag: "ARTIST", Is: "Joe", Now: "久石譲"},
		{Tracks: []string{"1-2"}, Tag: "TITLE", Is: "Two", Now: "Zwei"},
		{Tracks: []string{"2-9"}, Tag: "TITLE", Is: "Four"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	unread := model.TrackRow{Track: model.Track{Problem: "broken"}}
	got = Revised([]model.TrackRow{unread, row("TITLE", "Three")}, release)
	if want := want[:1]; !reflect.DeepEqual(got, want) {
		t.Errorf("unreadable, without a number: %+v", got)
	}
	if got := Revised(nil, release); got != nil {
		t.Errorf("no tracks: %+v", got)
	}
}
