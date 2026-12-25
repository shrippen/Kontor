package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/i18n"
	"kontor/internal/model"
)

const releaseID = "11111111-2222-3333-4444-555555555555"

// fakeBrainz has one release, or fails.
type fakeBrainz struct{ err error }

func (f *fakeBrainz) SearchBooks(context.Context, string, string) ([]model.BookHit, error) {
	book := model.Book{Title: "Fog <i>&", Authors: []string{"Lee, Ann"}, Narrators: []string{"<script>Eve"}, Date: "2004", Language: "german"}
	one := model.BookHit{Book: book, ID: "22222222-2222-3333-4444-555555555555", Tracks: 1}
	return []model.BookHit{{Book: book, ID: releaseID, Country: "DE", Format: "CD + CD", Tracks: 24}, one}, f.err
}

func (f *fakeBrainz) Book(context.Context, string) (model.Book, model.BookChapters, error) {
	return model.Book{Title: "Fog <i>&", Narrators: []string{"<script>Eve"}, Date: "2004"}, model.BookChapters{}, f.err
}

// Search, choice, fields, as with Audible: the page names MusicBrainz, and an
// answer of one service is not taken as one of the other.
func TestArrivalRelease(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.askBoth(t, &fakeBrainz{})
	fog, form := arrivalAt("", fogArrival), fogForm()
	a.page(t, fog, "Daten suchen", "Bei Audible suchen", `name="bei" value="musicbrainz"`, "Bei MusicBrainz suchen", "Zur ASIN nachschlagen")

	form.Set("bei", "musicbrainz")
	if to := a.send(t, "suchen", form); to != fog+"#audible" {
		t.Error(to)
	}
	body := a.page(t, fog, "Treffer bei MusicBrainz", "Fog &lt;i&gt;&amp;", "CD &#43; CD · 24 Titel · DE", ">1 Titel<", `name="release" value="`+releaseID+`"`)
	if strings.Contains(body, "Deine Dateien dauern") || strings.Contains(body, `name="treffer"`) {
		t.Error("a length, or a hit of Audible")
	}

	form.Del("bei")
	form.Set("release", releaseID)
	a.send(t, "holen", form)
	body = a.page(t, fog, "MusicBrainz zu „Fog", `name="aus.title" value="musicbrainz"`, `name="angebot" value="`+releaseID+`"`, `name="von" value="musicbrainz"`,
		"Vorgemerkt ist MusicBrainz")
	for _, field := range []string{"aus.asin", "aus.about", "aus.cover", "aus.chapters"} {
		if strings.Contains(body, `name="`+field+`"`) {
			t.Errorf("%s offered", field)
		}
	}

	form = a.window(t)
	form.Set("angebot", releaseID)
	form.Del("von") // a page that shows an offer of Audible
	if status := post(t, a.server, "/eingang/hoerbuch/uebernehmen", form, "same-origin"); status != http.StatusConflict {
		t.Errorf("another service: %d", status)
	}
	form.Set("von", "musicbrainz")
	form.Set("aus.narrators", "musicbrainz")
	a.send(t, "uebernehmen", form)
	if got := a.wanted(t); got.Narrators[0] != "<script>Eve" || got.ASIN != "B000000001" {
		t.Errorf("%+v", got)
	}
}

// Each reason names its service, in both languages.
func TestArrivalReleaseUnasked(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	mb := &fakeBrainz{err: musicbrainz.ErrRefused}
	a.askBoth(t, mb)
	fog, form := arrivalAt("", fogArrival), fogForm()
	form.Set("bei", "musicbrainz")
	a.send(t, "suchen", form)
	a.page(t, fog, "MusicBrainz ist nicht zu erreichen")

	mb.err = musicbrainz.ErrNotFound
	form.Set("release", releaseID)
	a.send(t, "holen", form)
	if body := a.page(t, fog, "MusicBrainz kennt diese Veröffentlichung nicht"); strings.Contains(body, "%!") {
		t.Error("a text filled wrongly")
	}

	for _, lang := range []i18n.Lang{"de", "en"} {
		if got := i18n.T(lang, "arrival.data.failed.norelease"); got == "arrival.data.failed.norelease" {
			t.Errorf("%s: no text", lang)
		}
		for _, key := range []string{"asking", "failed.busy", "failed.answer", "failed.unknown", "failed.away", "failed.own", "failed.odd"} {
			if got := i18n.T(lang, "arrival.data."+key, "X"); got == "arrival.data."+key || strings.Contains(got, "%!") {
				t.Errorf("%s %s: %q", lang, key, got)
			}
		}
	}
}
