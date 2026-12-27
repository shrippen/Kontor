package library_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// joeRelease is a release of an artist in another script, as the client gives it.
func joeRelease(t *testing.T, date, second string) model.Release {
	t.Helper()
	const joe = `[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}]`
	release, err := wrkit.ParseRelease([]byte(`{"id":"` + fogID + `","title":"Fog","date":"` + date + `","artist-credit":` + joe + `,
		"media":[{"position":1,"tracks":[{"position":1,"title":"One","artist-credit":` + joe + `},{"position":2,"title":"` + second + `","artist-credit":` + joe + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return release
}

// english is comparing with artist_language: en, the album tagged as an import
// writes the release: with the English name of its artist.
func english(t *testing.T) (world, *catalogue) {
	t.Helper()
	release := joeRelease(t, "2001", "Two")
	w, from := comparing(t, release, settings.Tags{})
	w.library.UseReleases(from, settings.DefaultArtistLanguage(), plan.TagRules{})
	for i, track := range checks.Named(release, settings.DefaultArtistLanguage()).Tracks {
		w.audio(t, fmt.Sprintf("%s/%d.flac", editFolder, i+1), track.Tags)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	return w, from
}

// What an import wrote differs in nothing, after saving and reading the
// release too.
func TestCompareEnglish(t *testing.T) {
	w, _ := english(t)
	found := w.compared(t, fogID)
	if got := differing(found); got != "" || found.ReleaseID != fogID {
		t.Errorf("%q: %+v", got, found)
	}
}

// What the owner left is settled by the same names as it was shown with (Z-03).
func TestTakenSettlesEnglish(t *testing.T) {
	w, from := english(t)
	from.releases[fogID] = joeRelease(t, "2002", "Two!")
	found := w.compared(t, fogID)
	var date []library.Picked
	for i, field := range found.Fields {
		if field.Tag == "DATE" {
			date = []library.Picked{{Field: i}}
		}
	}
	w.take(t, found, date)

	if err := w.library.CheckRevised(context.Background(), from, settings.DefaultArtistLanguage(), time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if all, err := w.library.Revised(); err != nil || len(all) != 0 {
		t.Errorf("asked again, nothing new: %+v, %v", all, err)
	}
}

// A comparison kept without the service's answer cannot name the artists: it is
// not shown, the owner asks again.
func TestCompareKeptUnnamed(t *testing.T) {
	w, _ := english(t)
	release := joeRelease(t, "2001", "Two")
	release.Source = nil
	if err := w.albums.SetCompared(editFolder, model.Compared{Release: release, Asked: time.Now()}); err != nil {
		t.Fatal(err)
	}
	found, err := w.library.Comparison(editFolder)
	if err != nil || found.ReleaseID != "" || len(found.Fields) > 0 {
		t.Errorf("%+v, %v", found, err)
	}
}

// An album still in the original script is offered the English name, from
// another release too, and each track its own (artist_language: en).
func TestCompareOriginalScript(t *testing.T) {
	const other = "99999999-2222-3333-4444-555555555555"
	credit := func(id, name, english string) string {
		return `[{"name":"` + name + `","artist":{"id":"` + id + `","name":"` + name + `","aliases":[{"locale":"en","primary":true,"name":"` + english + `"}]}}]`
	}
	release, err := wrkit.ParseRelease([]byte(`{"id":"` + other + `","title":"Fog","artist-credit":` + credit("joe", "久石譲", "Joe Hisaishi") + `,
		"media":[{"position":1,"tracks":[{"position":1,"title":"One","artist-credit":` + credit("joe", "久石譲", "Joe Hisaishi") + `},
		{"position":2,"title":"Two","artist-credit":` + credit("mai", "麻衣", "Mai") + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	w, from := comparing(t, fogEntry(), settings.Tags{})
	from.releases[other] = release
	w.library.UseReleases(from, settings.DefaultArtistLanguage(), plan.TagRules{})
	for i, artist := range []string{"久石譲", "麻衣"} {
		w.audio(t, fmt.Sprintf("%s/%d.flac", editFolder, i+1), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"久石譲"},
			"ARTIST": {artist}, "TITLE": {[]string{"One", "Two"}[i]}, "TRACKNUMBER": {fmt.Sprint(i + 1)}})
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})

	got := differing(w.compared(t, other))
	for _, want := range []string{"ALBUMARTIST  久石譲>Joe Hisaishi", "ARTIST 1.flac 久石譲>Joe Hisaishi", "ARTIST 2.flac 麻衣>Mai"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q: %q", want, got)
		}
	}
}

// A Latin name is never changed for its English alias.
func TestCompareLatinName(t *testing.T) {
	const doctors = `[{"name":"Die Ärzte","artist":{"id":"ae","name":"Die Ärzte","aliases":[{"locale":"en","primary":true,"name":"The Doctors"}]}}]`
	release, err := wrkit.ParseRelease([]byte(`{"id":"` + fogID + `","title":"Fog","artist-credit":` + doctors + `,
		"media":[{"position":1,"tracks":[{"position":1,"title":"One","artist-credit":` + doctors + `},{"position":2,"title":"Two","artist-credit":` + doctors + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	w, from := comparing(t, release, settings.Tags{})
	w.library.UseReleases(from, settings.DefaultArtistLanguage(), plan.TagRules{})
	for i, title := range []string{"One", "Two"} {
		w.audio(t, fmt.Sprintf("%s/%d.flac", editFolder, i+1), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Die Ärzte"},
			"ARTIST": {"Die Ärzte"}, "TITLE": {title}, "TRACKNUMBER": {fmt.Sprint(i + 1)}})
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})

	found := w.compared(t, fogID)
	if got := differing(found); strings.Contains(got, "Doctors") || strings.Contains(got, "ALBUMARTIST  ") || strings.Contains(got, "ARTIST  Die") {
		t.Errorf("%q", got)
	}
}

// MusicBrainz has no English name, the album a Latin one: the original script
// is listed, but not picked beforehand, also for who only wrote (T-02).
func TestCompareHoldsLatin(t *testing.T) {
	const joe = `[{"name":"久石譲","artist":{"id":"joe","name":"久石譲","country":"JP"}}]`
	release, err := wrkit.ParseRelease([]byte(`{"id":"` + fogID + `","title":"Fog","artist-credit":` + joe + `,
		"media":[{"position":1,"tracks":[{"position":1,"title":"One","artist-credit":` + joe + `,
		"recording":{"relations":[{"type":"producer","artist":{"id":"mai","name":"麻衣"}}]}},{"position":2,"title":"Two","artist-credit":` + joe + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	keeping := settings.DefaultArtistLanguage()
	keeping.Countries["JP"], keeping.Unknown = model.NamesOriginal, model.NamesOriginal

	for name, c := range map[string]struct {
		rules settings.ArtistLanguage
		held  bool
	}{"English wanted": {settings.DefaultArtistLanguage(), true}, "original wanted": {keeping, false}} {
		w, from := comparing(t, release, settings.Tags{})
		w.library.UseReleases(from, c.rules, plan.TagRules{})
		for i, title := range []string{"One", "Two"} {
			w.audio(t, fmt.Sprintf("%s/%d.flac", editFolder, i+1), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Joe Hisaishi"},
				"ARTIST": {"Joe Hisaishi"}, "PRODUCER": {"Mai"}, "TITLE": {title}, "TRACKNUMBER": {fmt.Sprint(i + 1)}})
		}
		w.scan(t, library.Result{Albums: 1, Read: 1})

		seen := map[string]bool{}
		for _, field := range w.compared(t, fogID).Fields {
			if field.Tag != "ALBUMARTIST" && field.Tag != "ARTIST" && field.Tag != "PRODUCER" || !field.Differ {
				continue
			}
			for _, row := range field.Rows {
				seen[field.Tag] = true
				if row.Held != c.held {
					t.Errorf("%s: %s %+v, want held %v", name, field.Tag, row, c.held)
				}
			}
		}
		if len(seen) != 3 {
			t.Errorf("%s: rows of %v", name, seen)
		}
	}
}
