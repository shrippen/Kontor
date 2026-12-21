package wrkit

import (
	"maps"
	"testing"

	"kontor/internal/model"
)

// Similarity scores a folder's tags against a release as wrtag does:
// 100 when they agree, less for each letter that differs; every field
// and track is named, so the page can show why.
func TestSimilarity(t *testing.T) {
	track := func(title string) model.Tags {
		return model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {title}, "LABEL": {"Harbour"}}
	}
	release := model.Release{Tracks: []model.ReleaseTrack{{Tags: track("Harbour")}, {Tags: track("Lights")}}}

	score, diffs := Similarity([]model.Tags{track("Harbour"), track("Lights")}, release)
	if score != 100 {
		t.Errorf("same tags: %v", score)
	}
	for _, d := range diffs {
		if !d.Equal {
			t.Errorf("%s differs: %q, %q", d.Field, d.Have, d.Want)
		}
	}

	score, diffs = Similarity([]model.Tags{track("Harbour"), track("Lites")}, release)
	if score >= 100 || score < 90 {
		t.Errorf("one title spelled otherwise: %v", score)
	}
	got := map[string]string{}
	for _, d := range diffs {
		if !d.Equal {
			got[d.Field] = d.Have + " | " + d.Want
		}
	}
	if want := map[string]string{"track 2": "Ann – Lites | Ann – Lights"}; !maps.Equal(got, want) {
		t.Errorf("differences %v, want %v", got, want)
	}

	// A track the folder lacks is a difference, without a score for it.
	_, diffs = Similarity([]model.Tags{track("Harbour")}, release)
	if last := diffs[len(diffs)-1]; last.Field != "track 2" || last.Have != "" || last.Equal {
		t.Errorf("missing track: %+v", last)
	}

	if score, _ := Similarity(nil, release); score != 0 {
		t.Errorf("no files: %v", score)
	}
}
