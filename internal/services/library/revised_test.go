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
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// catalogue answers by release ID; a missing one fails with err.
type catalogue struct {
	releases map[string]model.Release
	err      error
	asked    int
	during   func() // runs while one is asked for
}

func (c *catalogue) Release(_ context.Context, id string) (model.Release, error) {
	c.asked++
	if c.during != nil {
		c.during()
	}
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
		if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, at); err != nil {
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
	if err := repos.NewAlbums(w.db).SetRevised("Ann/0", "0", []model.Revision{{Tag: "ALBUM", Is: "a", Now: "b"}}, now.Add(-40*24*time.Hour), now.Add(-10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	from := &catalogue{err: errors.New("down")}
	for i, asked := range []int{3, 5, 5} {
		err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, now.Add(time.Duration(i)*time.Hour))
		if (err != nil) != (i == 0) || from.asked != asked {
			t.Errorf("round %d: asked %d, want %d, %v", i, from.asked, asked, err)
		}
	}
	if all, err := w.library.Revised(); err != nil || len(all) != 1 || all[0].Asked.Unix() != now.Add(-40*24*time.Hour).Unix() {
		t.Errorf("%+v, %v", all, err)
	}
	if done, all, err := w.library.AskedRevised(); err != nil || done != 1 || all != 5 {
		t.Errorf("compared %d of %d, %v", done, all, err)
	}
	if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, now.Add(26*time.Hour)); err == nil || from.asked != 8 {
		t.Errorf("a day later: asked %d, %v", from.asked, err)
	}
}

// An ID that is none ends no round: MusicBrainz was not asked.
func TestCheckRevisedBadID(t *testing.T) {
	w, now := newWorld(t), time.Now()
	for i := range 4 {
		w.putFog(t, fmt.Sprint("Ann/", i), fmt.Sprint(i))
	}
	from := &catalogue{err: fmt.Errorf("%w: 1", musicbrainz.ErrID)}
	for range 2 {
		if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, now); err != nil || from.asked != 4 {
			t.Errorf("asked %d, %v", from.asked, err)
		}
	}
}

// An album that became another while its old entry was asked for is not
// compared with that.
func TestCheckRevisedChanged(t *testing.T) {
	w, now := newWorld(t), time.Now()
	w.putFog(t, "Ann/Fog", "fog")
	from := &catalogue{releases: map[string]model.Release{"fog": fogRelease("The Fog"), "other": fogRelease("Fog")}}
	from.during = func() { w.putFog(t, "Ann/Fog", "other") }
	for range 2 {
		if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, now); err != nil {
			t.Fatal(err)
		}
		from.during = nil
		if all, err := w.library.Revised(); err != nil || len(all) != 0 {
			t.Errorf("%+v, %v", all, err)
		}
	}
	if from.asked != 2 {
		t.Errorf("asked %d", from.asked)
	}
}

// rulesOf are the rules behind the two cases below.
var rulesOf = map[model.ArtistNames]settings.ArtistLanguage{model.NamesEnglish: settings.DefaultArtistLanguage(), model.NamesOriginal: settings.ArtistLanguage{}}

// With English names on import an album is right with its artists in either
// script; another name is a difference.
func TestCheckRevisedNames(t *testing.T) {
	const source = `{"id":"fog","artist-credit":[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}],
		"media":[{"tracks":[{"position":1,"title":"One"}]}]}`
	release, err := wrkit.ParseRelease([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	for artist, want := range map[string]map[model.ArtistNames]string{
		"Joe Hisaishi": {model.NamesEnglish: "", model.NamesOriginal: "久石譲"},
		"久石譲":          {model.NamesEnglish: "", model.NamesOriginal: ""},
		"Joe":          {model.NamesEnglish: "Joe Hisaishi", model.NamesOriginal: "久石譲"},
	} {
		for names, now := range want {
			w := newWorld(t)
			entry := model.Entry{Album: model.Album{Folder: "a", ReleaseID: "fog"},
				Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: model.Tags{model.TagAlbumArtist: {artist}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}}}}}}
			if err := w.albums.Put([]model.Entry{entry}); err != nil {
				t.Fatal(err)
			}
			from := &catalogue{releases: map[string]model.Release{"fog": release}}
			if err := w.library.CheckRevised(context.Background(), from, rulesOf[names], time.Now()); err != nil {
				t.Fatal(err)
			}
			all, err := w.library.Revised()
			got := ""
			for _, album := range all {
				got += album.Changes[0].Now
			}
			if err != nil || got != now {
				t.Errorf("%s, %s: %q, want %q, %v", artist, names, got, now, err)
			}
		}
	}
}

// An album completed later may have its artist in both scripts.
func TestCheckRevisedMixed(t *testing.T) {
	const joe = `[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}]`
	release, err := wrkit.ParseRelease([]byte(`{"id":"fog","media":[{"position":1,"tracks":[
		{"position":1,"title":"One","artist-credit":` + joe + `},{"position":2,"title":"Two","artist-credit":` + joe + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	row := func(artist, title, number string) model.TrackRow {
		return model.TrackRow{Name: number + ".flac", Track: model.Track{Tags: model.Tags{model.TagArtist: {artist}, "TITLE": {title}, "TRACKNUMBER": {number}}}}
	}
	w := newWorld(t)
	entry := model.Entry{Album: model.Album{Folder: "a", ReleaseID: "fog"}, Tracks: []model.TrackRow{row("久石譲", "One", "1"), row("Joe Hisaishi", "Two", "2")}}
	if err := w.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	from := &catalogue{releases: map[string]model.Release{"fog": release}}
	if err := w.library.CheckRevised(context.Background(), from, settings.DefaultArtistLanguage(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if all, err := w.library.Revised(); err != nil || len(all) != 0 {
		t.Errorf("%+v %v", all, err)
	}
}
