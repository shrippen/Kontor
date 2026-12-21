package paths

import (
	"path"
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// %aunique as in beets: alone an album gets nothing; with others of the
// same keys, the first disambiguator whose values all differ, in brackets.
func TestAunique(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album%aunique{}/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	album := func(year, label, id string) model.Tags {
		return model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "TITLE": {"Song"}, "DATE": {year},
			"LABEL": {label}, "RELEASETYPE": {"album"}, "MUSICBRAINZ_ALBUMID": {id}}
	}
	folder := func(tags model.Tags, among *Catalogue, self string) string {
		t.Helper()
		track, err := rules.TrackAmong(tags, ".flac", among, self)
		if err != nil {
			t.Fatal(err)
		}
		return path.Dir(track)
	}

	alone := NewCatalogue()
	alone.Add("a", album("2001", "X", "id-a"))
	alone.Add("b", model.Tags{"ALBUMARTIST": {"Bo"}, "ALBUM": {"One"}, "TITLE": {"Song"}})
	if got := folder(album("2001", "X", "id-a"), alone, "a"); got != "Ann/One" {
		t.Errorf("alone: %s", got)
	}

	// The years differ: the year tells them apart (albumtype is the same).
	years := NewCatalogue()
	years.Add("a", album("2001", "X", "id-a"))
	years.Add("b", album("2005", "X", "id-b"))
	if got := folder(album("2005", "X", "id-b"), years, "b"); got != "Ann/One [2005]" {
		t.Errorf("years: %s", got)
	}

	// A new album, not yet in the catalogue, counts in its group.
	if got := folder(album("2009", "X", "id-c"), years, ""); got != "Ann/One [2009]" {
		t.Errorf("new: %s", got)
	}

	// Same year, label tells: years are not all different.
	labels := NewCatalogue()
	labels.Add("a", album("2001", "X", "id-a"))
	labels.Add("b", album("2001", "Y", "id-b"))
	if got := folder(album("2001", "Y", "id-b"), labels, "b"); got != "Ann/One [Y]" {
		t.Errorf("labels: %s", got)
	}

	// Nothing tells them apart: the start of the release ID does.
	same := NewCatalogue()
	same.Add("a", album("2001", "X", "0123456789-a"))
	same.Add("b", album("2001", "X", "abcdefghij-b"))
	if got := folder(album("2001", "X", "abcdefghij-b"), same, "b"); got != "Ann/One [abcdefgh]" {
		t.Errorf("same: %s", got)
	}

	// Without a catalogue nothing is known of others.
	if got := folder(album("2001", "X", "id-a"), nil, ""); got != "Ann/One" {
		t.Errorf("no catalogue: %s", got)
	}
}

// The owner's rules name the keys, disambiguators and brackets.
func TestAuniqueArguments(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album%aunique{album,label country,()}/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	among := NewCatalogue()
	among.Add("a", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "LABEL": {"X"}, "RELEASECOUNTRY": {"DE"}})
	among.Add("b", model.Tags{"ALBUMARTIST": {"Bo"}, "ALBUM": {"One"}, "LABEL": {"X"}, "RELEASECOUNTRY": {"GB"}})
	track, err := rules.TrackAmong(model.Tags{"ALBUMARTIST": {"Bo"}, "ALBUM": {"One"}, "TITLE": {"S"}, "LABEL": {"X"}, "RELEASECOUNTRY": {"GB"}}, ".flac", among, "b")
	if err != nil {
		t.Fatal(err)
	}
	if got := path.Dir(track); got != "Bo/One (GB)" {
		t.Errorf("got %s", got)
	}
}

// As in beets, a blank third argument means no brackets.
func TestAuniqueNoBrackets(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album%aunique{,,}/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	among := NewCatalogue()
	among.Add("a", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "DATE": {"2001"}})
	among.Add("b", model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "DATE": {"2005"}})
	track, err := rules.TrackAmong(model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"One"}, "TITLE": {"S"}, "DATE": {"2005"}}, ".flac", among, "b")
	if err != nil {
		t.Fatal(err)
	}
	if got := path.Dir(track); got != "Ann/One 2005" {
		t.Errorf("got %s", got)
	}
}

// A name %aunique does not know is refused, as $name is: else all albums
// would fall in one group.
func TestAuniqueUnknownField(t *testing.T) {
	for _, rule := range []string{"$album%aunique{nokey,year}/$title", "$album%aunique{album,nokey}/$title"} {
		if _, err := New(settings.Paths{Rules: []settings.PathRule{{Path: rule}}}); err == nil {
			t.Errorf("%s: accepted", rule)
		}
	}
	// beets' default names it; Kontor reads no such tag, it stays empty.
	if _, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$album%aunique{album,releasegroupdisambig}/$title"}}}); err != nil {
		t.Error(err)
	}
}
