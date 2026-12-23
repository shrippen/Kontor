package library_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// catalogue answers by release ID; a missing one fails with err.
type catalogue struct {
	releases map[string]model.Release
	err      error
	asked    int
}

func (c *catalogue) Release(_ context.Context, id string) (model.Release, error) {
	c.asked++
	release, ok := c.releases[id]
	if !ok {
		return release, c.err
	}
	return release, nil
}

func fogRelease(title string) model.Release {
	return model.Release{Tracks: []model.ReleaseTrack{{Tags: model.Tags{"ALBUM": {title}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}}}}}
}

func (w world) putFog(t *testing.T, folder, release string) {
	t.Helper()
	entry := model.Entry{Album: model.Album{Folder: folder, Artist: "Ann", Title: "Fog", ReleaseID: release},
		Tracks: []model.TrackRow{{Name: "1.flac", Title: "One", Track: model.Track{Tags: model.Tags{"ALBUM": {"Fog"}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}}}}}}
	if err := w.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
}

// An album is asked for once a month and when it was read anew. Hidden
// differences come back once they are others; an entry that is gone is one.
func TestCheckRevised(t *testing.T) {
	w, now := newWorld(t), time.Now()
	w.putFog(t, "Ann/Fog", "fog")
	w.putFog(t, "Ann/Own", "")
	from := &catalogue{releases: map[string]model.Release{"fog": fogRelease("The Fog")}, err: musicbrainz.ErrNotFound}
	check := func(at time.Time, asked int, want string) {
		t.Helper()
		if err := w.library.CheckRevised(context.Background(), from, at); err != nil {
			t.Fatal(err)
		}
		all, err := w.library.Revised()
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, album := range all {
			for _, c := range album.Changes {
				got += album.Folder + ": " + c.Tag + " " + c.Now + "\n"
			}
		}
		if got != want || from.asked != asked {
			t.Errorf("asked %d, want %d: %q, want %q", from.asked, asked, got, want)
		}
	}

	check(now, 1, "Ann/Fog: ALBUM The Fog\n")
	check(now.Add(29*24*time.Hour), 1, "Ann/Fog: ALBUM The Fog\n")
	if err := w.library.HideRevised("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	check(now.Add(31*24*time.Hour), 2, "")
	from.releases["fog"] = fogRelease("Fog!")
	check(now.Add(62*24*time.Hour), 3, "Ann/Fog: ALBUM Fog!\n")
	w.putFog(t, "Ann/Fog", "fog")
	from.releases["fog"] = fogRelease("Fog")
	check(now, 4, "")
	w.putFog(t, "Ann/Fog", "merged")
	check(now, 5, "Ann/Fog: MUSICBRAINZ_ALBUMID \n")
	if done, all, err := w.library.AskedRevised(); err != nil || done != 1 || all != 1 {
		t.Errorf("%d of %d, %v", done, all, err)
	}
}

// While MusicBrainz is down a round ends early; what failed waits a day and
// holds up no other, what is known stays.
func TestCheckRevisedOutage(t *testing.T) {
	w, now := newWorld(t), time.Now()
	for i := range 5 {
		w.putFog(t, fmt.Sprint("Ann/", i), fmt.Sprint(i))
	}
	if err := repos.NewAlbums(w.db).SetRevised("Ann/0", []model.Revision{{Tag: "ALBUM", Is: "a", Now: "b"}}, now.Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	from := &catalogue{err: errors.New("down")}
	for i, asked := range []int{3, 5, 5} {
		err := w.library.CheckRevised(context.Background(), from, now.Add(time.Duration(i)*time.Hour))
		if (err != nil) != (i == 0) || from.asked != asked {
			t.Errorf("round %d: asked %d, want %d, %v", i, from.asked, asked, err)
		}
	}
	if all, err := w.library.Revised(); err != nil || len(all) != 1 {
		t.Errorf("%+v, %v", all, err)
	}
	if err := w.library.CheckRevised(context.Background(), from, now.Add(26*time.Hour)); err == nil || from.asked != 8 {
		t.Errorf("a day later: asked %d, %v", from.asked, err)
	}
}
