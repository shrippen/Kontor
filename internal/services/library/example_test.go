package library

import (
	"errors"
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
)

// exampleService knows the albums in these folders ("Artist/Album"), all of
// 2001, under the rule $albumartist/$album.
func exampleService(t *testing.T, folders ...string) *Service {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	albums := repos.NewAlbums(d)
	for _, folder := range folders {
		artist, title := filepath.Split(folder)
		artist = filepath.Clean(artist)
		tags := model.Tags{"ALBUM": {title}, "ALBUMARTIST": {artist}, "TITLE": {"A"}, "DATE": {"2001"}}
		entry := model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: title},
			Tracks: []model.TrackRow{{Name: "0.flac", Track: model.Track{Problem: "broken"}}, {Name: "1.flac", Track: model.Track{Tags: tags}}}}
		if err := albums.Put([]model.Entry{entry}); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	return New(albums, repos.NewMark(d), nil, rules)
}

const (
	sameRules = "rules: [{path: $albumartist/$album/$title}]"
	yearRules = "rules: [{path: '$albumartist/$year $album/$title'}]"
)

// The example is an album that would move; where none would, one that stays.
// Albums of one title are left out: %aunique needs all others to tell them
// apart. So is an album whose new folder is taken.
func TestExample(t *testing.T) {
	fog := Example{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", New: "Ann/2001 Fog", File: "A.flac"}
	stays := fog
	stays.New = fog.Folder
	for name, c := range map[string]struct {
		folders []string
		text    string
		want    Example
	}{
		"moves":   {[]string{"Ann/Fog", "Bo/Sea"}, yearRules, fog},
		"stays":   {[]string{"Ann/Fog", "Bo/Sea"}, sameRules, stays},
		"twins":   {[]string{"Aaa/Sea", "Ann/Fog", "Bo/sea"}, yearRules, fog},
		"taken":   {[]string{"Ann/1", "Ann/2001 1"}, yearRules, Example{Folder: "Ann/2001 1", Artist: "Ann", Title: "2001 1", New: "Ann/2001 2001 1", File: "A.flac"}},
		"nothing": {nil, yearRules, Example{}},
	} {
		if got, err := exampleService(t, c.folders...).Example(c.text); err != nil || got != c.want {
			t.Errorf("%s: %+v, want %+v, %v", name, got, c.want, err)
		}
	}
	if _, err := exampleService(t, "Ann/Fog").Example("rules: ["); !errors.Is(err, ErrRules) {
		t.Error("rules that do not work:", err)
	}
}

// An album the last scan found in the wrong folder comes before one in place,
// however many are in place.
func TestExampleWanted(t *testing.T) {
	var folders []string
	for _, title := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t", "u", "v"} {
		folders = append(folders, "Ann/"+title)
	}
	s := exampleService(t, append(folders, "Zoe/Sun")...)
	if err := s.albums.SetWanted(map[string]model.Wanted{"Ann/a": {NoPath: true}, "Zoe/Sun": {Path: "Zoe/Moon"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Example(yearRules); err != nil || got.Folder != "Zoe/Sun" || got.New != "Zoe/2001 Sun" {
		t.Errorf("%+v, %v", got, err)
	}
}
