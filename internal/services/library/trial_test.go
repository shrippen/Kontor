package library

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

func TestTry(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for folder, tags := range map[string]model.Tags{
		"Ann/Fog":      {"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}, "DATE": {"2001"}, "TRACKNUMBER": {"1"}},
		"Ann/Fog live": {"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}, "DATE": {"2001"}},
		"Bo/Sea":       {"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"B"}, "DATE": {"2002"}},
		"Bo/Lost":      {"ALBUM": {"Lost"}, "TITLE": {"B"}},
	} {
		entries = append(entries, model.Entry{Album: model.Album{Folder: folder, Tracks: 1}, Tracks: []model.TrackRow{{Name: "x.flac", Track: model.Track{Tags: tags}}}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s := New(albums, repos.NewMark(d), nil, rules)

	// Its own text changes nothing.
	text, err := s.RulesText()
	if err != nil {
		t.Fatal(err)
	}
	if want := "paths:\n  rules:\n    - path: $albumartist/$album/$title\n"; text.Text != want || text.Stamp != "" {
		t.Errorf("text %+v, want %q", text, want)
	}
	if got, err := s.Try(text.Text); err != nil || !reflect.DeepEqual(got, Trial{Albums: 4, NoPath: 1, OffNow: 2, Off: 2, Example: Example{Folder: "Ann/Fog", New: "Ann/Fog", File: "A.flac"}}) {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := s.Try("rules: [{path: $albumartist/$album/$track $title}]"); err != nil || !reflect.DeepEqual(got, Trial{Albums: 4, NoPath: 1, OffNow: 2, Off: 2, Renamed: 3, Example: Example{Folder: "Ann/Fog", New: "Ann/Fog", File: "01 A.flac"}}) {
		t.Errorf("other names: %+v, %v", got, err)
	}

	got, err := s.Try(strings.Replace(text.Text, "$album/", "$year $album/", 1))
	want := Trial{Albums: 4, NoPath: 1, OffNow: 2, Off: 4, Clashes: 2, Moves: []Move{
		{Folder: "Ann/Fog", Now: "Ann/Fog", New: "Ann/2001 Fog", File: "A.flac", Clash: true},
		{Folder: "Ann/Fog live", Now: "Ann/Fog", New: "Ann/2001 Fog", File: "A.flac", Clash: true},
		{Folder: "Bo/Sea", Now: "Bo/Sea", New: "Bo/2002 Sea", File: "B.flac"},
	}, Example: Example{Folder: "Bo/Sea", New: "Bo/2002 Sea", File: "B.flac"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
}

// Rules that do not work are told from other errors.
func TestTryBad(t *testing.T) {
	s := New(nil, nil, nil, nil)
	for _, bad := range []string{"", "rules: [", "rules: [{path: $album}]", "paths: {rules: [{path: a/$nonsense}]}", "read_only: false"} {
		if _, err := s.Try(bad); !errors.Is(err, ErrRules) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// decomposed is the folder of an album by "Bj\u00f6", "o" and the two dots apart.
const decomposed = "Bjo\u0308/Sea"

// decomposedAlbum is an album in that folder, in a catalogue of its own.
func decomposedAlbum(t *testing.T) (*Service, model.Entry) {
	t.Helper()
	s := exampleService(t)
	tags := model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Bj\u00f6"}, "TITLE": {"A"}, "DATE": {"2001"}}
	entry := model.Entry{Album: model.Album{Folder: decomposed, Title: "Sea"}, Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: tags}}}}
	if err := s.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	return s, entry
}

// An umlaut written as two characters names the same folder: the album is in
// its place for the count, the list, the example and the maintenance.
func TestTryDecomposed(t *testing.T) {
	s, _ := decomposedAlbum(t)
	for _, text := range []string{sameRules, "rules: [{path: '$albumartist/$album%aunique{}/$title'}]"} {
		got, err := s.Try(text)
		if err != nil || got.Off != 0 || got.OffNow != 0 || len(got.Moves) != 0 || got.Example.Folder != decomposed || got.Example.New != decomposed {
			t.Errorf("%s: %+v, %v", text, got, err)
		}
	}
	if err := s.want(); err != nil {
		t.Fatal(err)
	}
	if wanted, err := s.albums.Wanted(); err != nil || len(wanted) != 0 {
		t.Errorf("%+v, %v", wanted, err)
	}
}

// Its folder is taken, also for one that would write the umlaut as one.
func TestTakenDecomposed(t *testing.T) {
	s, entry := decomposedAlbum(t)
	entry.Album.Folder = "new/Sea"
	if err := s.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	if err := s.want(); err != nil {
		t.Fatal(err)
	}
	if wanted, err := s.albums.Wanted(); err != nil || len(wanted) != 0 {
		t.Errorf("a move onto its own folder: %+v, %v", wanted, err)
	}
}

// A soundtrack beside its artist left only the special rule, also with the
// umlaut in its folder written as two characters.
func TestEscapedDecomposed(t *testing.T) {
	s, entry := decomposedAlbum(t)
	entry.Tracks[0].Tags[model.TagReleaseType] = []string{"soundtrack"}
	if err := s.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"albumtypes": "soundtrack"}, Path: "Soundtracks/$album/$title"}, {Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.rules = rules

	if err := s.want(); err != nil {
		t.Fatal(err)
	}
	if wanted, err := s.albums.Wanted(); err != nil || wanted[decomposed].Rule != "albumtypes: soundtrack" {
		t.Errorf("%+v, %v", wanted, err)
	}
}

// A folder a scan has filled since it was proposed is offered to no other,
// however its umlaut is written.
func TestHintsTakenDecomposed(t *testing.T) {
	s, entry := decomposedAlbum(t)
	entry.Album.Folder = "new/Sea"
	if err := s.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	if err := s.albums.SetWanted(map[string]model.Wanted{"new/Sea": {Path: "Bj\u00f6/Sea"}}); err != nil {
		t.Fatal(err)
	}
	hints, err := s.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintFolder {
			t.Errorf("%s is to go to %q, which is taken", h.Card.Folder, h.Want)
		}
	}
}

// The same where only the small letter has a sign of its own.
func TestEscapedOneSign(t *testing.T) {
	s, entry := decomposedAlbum(t)
	entry.Album.Folder = "\u1e97/Sea"
	entry.Tracks[0].Tags[model.TagAlbumArtist] = []string{"T\u0308"}
	entry.Tracks[0].Tags[model.TagReleaseType] = []string{"soundtrack"}
	if err := s.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"albumtypes": "soundtrack"}, Path: "Soundtracks/$album/$title"}, {Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.rules = rules

	if err := s.want(); err != nil {
		t.Fatal(err)
	}
	if wanted, err := s.albums.Wanted(); err != nil || wanted[entry.Album.Folder].Rule != "albumtypes: soundtrack" {
		t.Errorf("%+v, %v", wanted, err)
	}
}
