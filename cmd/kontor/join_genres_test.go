package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A preview that completes an album says genres are missing only if a track it
// adds lacks one; those that stay in the inbox do not count (#425).
func TestJoinNoGenres(t *testing.T) {
	for name, c := range map[string]struct {
		genre string // of the one track that joins
		want  bool
	}{"has its genre": {"Jazz", false}, "has none": {"", true}} {
		t.Run(name, func(t *testing.T) {
			a, folders, matches := joinApp(t, joinInbox)
			tags := model.Tags{model.TagAlbum: {"old album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
				model.TagTitle: {"Fog"}, model.TagTrack: {"3"}}
			if c.genre != "" {
				tags[model.TagGenre] = []string{c.genre}
			}
			testkit.Audio(t, filepath.Join(folders[model.RootInbox], joinInbox, "track 3.flac"), tags)
			a.prep.UseGenres(&lastFM{err: errors.New("down")})
			searchAll(t, a)
			joinSure(t, matches, joinInbox, 80)
			partAlbum(t, a, folders)

			got, err := a.inbox.PreviewJoin(context.Background(), joinInbox, testRelease)
			if err != nil {
				t.Fatal(err)
			}
			report, err := a.changes.Report(got.Change.ID)
			if err != nil {
				t.Fatal(err)
			}
			if said := report.NoGenres != ""; said != c.want {
				t.Errorf("no genres %q", report.NoGenres)
			}
		})
	}
}
