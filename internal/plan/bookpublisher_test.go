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

// audiobookshelf embeds the publisher as COPYRIGHT. It counts only without a
// publisher tag, and not if it states rights, as in files of Audible.
func TestReadBookCopyright(t *testing.T) {
	for text, want := range map[string]string{
		"Fog House": "Fog House", "1C Publishing": "1C Publishing",
		"©2020 Ann (P)2020 Fog House": "", "© Ann": "", "℗ Fog House": "",
		"(c) Ann": "", "(C) Ann": "", "(p) Fog House": "", "(P) Fog House": "",
		"Copyright Ann": "", "COPYRIGHT by Ann": "", "Fog House 2020": "",
		"Ann Lee. All rights reserved": "", "Alle Rechte vorbehalten": "", "Copr. Ann": "", "Copper House": "Copper House",
	} {
		if got := plan.ReadBook(model.Tags{"COPYRIGHT": {text}}).Publisher; got != want {
			t.Errorf("%q: publisher %q, want %q", text, got, want)
		}
	}
	if got := plan.ReadBook(model.Tags{"COPYRIGHT": {"Fog House", "©2020 Ann"}}).Publisher; got != "" {
		t.Errorf("rights as second value: publisher %q", got)
	}
	for _, own := range []string{"PUBLISHER", "TPUB", "LABEL"} {
		if got := plan.ReadBook(model.Tags{own: {"House"}, "COPYRIGHT": {"Other"}}).Publisher; got != "House" {
			t.Errorf("%s beside COPYRIGHT: %q", own, got)
		}
	}
}

// An emptied publisher must not come back from COPYRIGHT; rights stay.
func TestEditBookCopyright(t *testing.T) {
	for name, c := range map[string]struct {
		has        model.Tags
		publisher  string
		copyrights []string
	}{
		"emptied":        {model.Tags{"COPYRIGHT": {"House"}}, "", nil},
		"emptied, other": {model.Tags{"PUBLISHER": {"House"}, "COPYRIGHT": {"Other"}}, "", nil},
		"emptied, right": {model.Tags{"PUBLISHER": {"House"}, "COPYRIGHT": {"©2020 Ann"}}, "", []string{"©2020 Ann"}},
		"emptied, both":  {model.Tags{"PUBLISHER": {"House"}, "COPYRIGHT": {"House", "©2020 Ann"}}, "", []string{"House", "©2020 Ann"}},
		"changed":        {model.Tags{"COPYRIGHT": {"House"}}, "Home", []string{"House"}},
	} {
		was := plan.ReadBook(c.has)
		now := was
		now.Publisher = c.publisher
		after, err := written(t, maps.Clone(c.has), was, now)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !slices.Equal(after["COPYRIGHT"], c.copyrights) {
			t.Errorf("%s: COPYRIGHT %q, want %q", name, after["COPYRIGHT"], c.copyrights)
		}
		if got := plan.ReadBook(after).Publisher; got != c.publisher {
			t.Errorf("%s: publisher %q, want %q", name, got, c.publisher)
		}
	}
}
