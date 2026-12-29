package plan_test

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Taking a book in removes another name only where it says the same; comment
// and description go as they did.
func TestBookKeepsOtherNames(t *testing.T) {
	has := model.Tags{"SUBTITLE": {"Old"}, "TIT3": {"Else"}, "PUBLISHER": {"House"}, "TPUB": {"House"}, "LABEL": {"Another"},
		"PODCASTDESC": {"Dry."}, "DESCRIPTION": {"Other."}, "COMMENT": {"Ripped."}}
	from := plan.BookFiles{Path: "Ann/Fog/Fog.m4b", Folder: "auto/Audiobooks/Fog", Sum: "s",
		Track: model.Track{Place: model.Place{Root: model.RootInbox, Rel: "auto/Audiobooks/Fog/a.m4b"}, Tags: has},
		Held:  []plan.Held{{Name: "a.m4b", Sum: "s"}}, Was: plan.ReadBook(has)}
	for name, c := range map[string]struct {
		publisher string
		want      map[string]string
	}{
		"untouched": {"House", map[string]string{"TIT3": "Else", "LABEL": "Another", "TPUB": "", "DESCRIPTION": "", "COMMENT": "Ripped."}},
		"changed":   {"Home", map[string]string{"TIT3": "Else", "LABEL": "Another", "TPUB": "", "PUBLISHER": "Home"}},
		"emptied":   {"", map[string]string{"LABEL": "", "TPUB": "", "PUBLISHER": ""}},
	} {
		book := from.Was
		book.Publisher = c.publisher
		change, err := plan.Book(book, from, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		after := change.Steps[0].After
		for tag, want := range c.want {
			got, listed := after[tag]
			if !listed {
				got = has[tag]
			}
			if len(got) == 0 {
				got = []string{""} // gone
			}
			if !slices.Equal(got, []string{want}) {
				t.Errorf("%s: %s = %q, want %q", name, tag, got, want)
			}
		}
	}
}
