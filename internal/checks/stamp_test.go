package checks_test

import (
	"testing"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// The order of the tracks does not count; a tag does.
func TestStamp(t *testing.T) {
	two, ten := model.TrackRow{Name: "2.flac"}, model.TrackRow{Name: "10.flac"}
	want := checks.Stamp(model.Entry{Tracks: []model.TrackRow{two, ten}})
	if got := checks.Stamp(model.Entry{Tracks: []model.TrackRow{ten, two}}); got != want {
		t.Error("the order counts")
	}
	two.Tags = model.Tags{"TITLE": {"One"}}
	if got := checks.Stamp(model.Entry{Tracks: []model.TrackRow{two, ten}}); got == want {
		t.Error("a tag does not count")
	}
}
