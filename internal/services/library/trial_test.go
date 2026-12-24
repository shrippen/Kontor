package library

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
)

func TestTry(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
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
