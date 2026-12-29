package plan_test

import (
	"maps"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Subtitle and publisher go by the names audiobookshelf reads (prober.js:
// subtitle, tit3; publisher, tpub), and by the one TagLib has for TPUB.
func TestReadBookPublisher(t *testing.T) {
	for name, c := range map[string]struct {
		tags                model.Tags
		subtitle, publisher string
	}{
		"own":   {model.Tags{"SUBTITLE": {"A Novel"}, "PUBLISHER": {"House"}}, "A Novel", "House"},
		"frame": {model.Tags{"TIT3": {"A Novel"}, "TPUB": {"House"}}, "A Novel", "House"},
		"label": {model.Tags{"LABEL": {"House"}}, "", "House"},
		"order": {model.Tags{"SUBTITLE": {" "}, "TIT3": {"Old"}, "PUBLISHER": {"House"}, "TPUB": {"Mid"}, "LABEL": {"Far"}}, "Old", "House"},
	} {
		if got := plan.ReadBook(c.tags); got.Subtitle != c.subtitle || got.Publisher != c.publisher {
			t.Errorf("%s: %q, %q", name, got.Subtitle, got.Publisher)
		}
	}

	want := model.Book{Title: "Fog", Subtitle: "A Novel", Publisher: "House"}
	if got := plan.ReadBook(plan.BookTags(want)); got.Subtitle != want.Subtitle || got.Publisher != want.Publisher {
		t.Errorf("round trip: %+v", got)
	}
}

// A changed name takes along the other names that said the same; one that says
// something else stays, unless there is to be none.
func TestEditBookPublisher(t *testing.T) {
	has := model.Tags{"SUBTITLE": {"Old"}, "TIT3": {"Old"}, "PUBLISHER": {"House"}, "TPUB": {"House"}, "LABEL": {"Another"}}
	for name, c := range map[string]struct {
		subtitle, publisher string
		want                map[string]string
	}{
		"changed": {"New", "Home", map[string]string{"SUBTITLE": "New", "TIT3": "", "PUBLISHER": "Home", "TPUB": "", "LABEL": "Another"}},
		"emptied": {"", "", map[string]string{"SUBTITLE": "", "TIT3": "", "PUBLISHER": "", "TPUB": "", "LABEL": ""}},
		"kept":    {"Old", "Home", map[string]string{"SUBTITLE": "Old", "TIT3": "Old", "PUBLISHER": "Home", "TPUB": "", "LABEL": "Another"}},
	} {
		was := plan.ReadBook(has)
		now := was
		now.Subtitle, now.Publisher = c.subtitle, c.publisher
		after, err := written(t, maps.Clone(has), was, now)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for tag, want := range c.want {
			if len(after[tag]) == 0 {
				after[tag] = []string{""} // gone
			}
			if !slices.Equal(after[tag], []string{want}) {
				t.Errorf("%s: %s = %q, want %q", name, tag, after[tag], want)
			}
		}
	}
}
