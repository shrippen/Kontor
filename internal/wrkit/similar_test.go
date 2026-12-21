package wrkit

import (
	"testing"

	"kontor/internal/model"
)

// Similarity scores a folder's tags against a release as wrtag does:
// 100 when they agree, less for each letter that differs.
func TestSimilarity(t *testing.T) {
	track := func(title string) model.Tags {
		return model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {title}, "LABEL": {"Harbour"}}
	}
	release := model.Release{Tracks: []model.ReleaseTrack{{Tags: track("Harbour")}, {Tags: track("Lights")}}}

	if score := Similarity([]model.Tags{track("Harbour"), track("Lights")}, release); score != 100 {
		t.Errorf("same tags: %v", score)
	}
	if score := Similarity([]model.Tags{track("Harbour"), track("Lites")}, release); score >= 100 || score < 90 {
		t.Errorf("one title spelled otherwise: %v", score)
	}
	// A track the folder lacks counts for nothing, as in wrtag.
	if score := Similarity([]model.Tags{track("Harbour")}, release); score != 100 {
		t.Errorf("missing track: %v", score)
	}
	if score := Similarity(nil, release); score != 0 {
		t.Errorf("no files: %v", score)
	}
}
