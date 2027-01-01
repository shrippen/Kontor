package web_test

import (
	"fmt"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// The pages of the tag rules and of the changed entries of a full collection
// answer within the budget.
func TestSpeedTagPages(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	tags := model.Tags{"GENRE": {"Pop"}, "COMMENT": {"x"}}
	for i := range 30 {
		tags[fmt.Sprintf("TAG%d", i)] = []string{"some value"}
	}
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i), Title: fmt.Sprint(i), ReleaseID: "r"},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: tags}}}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		changes := []model.Revision{{Tag: "ALBUM", Is: "a", Now: "b"}}
		if err := albums.SetRevised(e.Album.Folder, "r", changes, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	lib.UseTags(settings.Tags{Keep: []string{"GENRE"}, Ignore: []string{"GENRES"}, Remove: []string{"COMMENT"}})
	server := serve(t, d, lib)
	timed(t, server, "/einstellungen/tagregeln")
	timed(t, server, "/wartung/eintraege")
}
