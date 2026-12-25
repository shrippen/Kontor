package web_test

import (
	"context"
	"html"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const releaseID = "11111111-2222-3333-4444-555555555555"

// fakeBrainz has one release, or fails.
type fakeBrainz struct {
	front    []byte // at the Cover Art Archive; nil: it has none
	err      error
	chapters model.BookChapters
}

func (f *fakeBrainz) SearchBooks(context.Context, string, string) ([]model.BookHit, error) {
	book := model.Book{Title: "Fog <i>&", Authors: []string{"Lee, Ann"}, Narrators: []string{"<script>Eve"}, Date: "2004", Language: "german"}
	one := model.BookHit{Book: book, ID: "22222222-2222-3333-4444-555555555555", Tracks: 1}
	return []model.BookHit{{Book: book, ID: releaseID, Country: "DE", Format: "CD + CD", Tracks: 24}, one}, f.err
}

// fakeCovers is Amazon's pictures with the archive's.
type fakeCovers struct {
	*fakeAudible
	brainz *fakeBrainz
}

func (f fakeCovers) Front(context.Context, string, string) ([]byte, error) {
	return f.brainz.front, nil
}

func (f *fakeBrainz) Book(context.Context, string) (model.Book, model.BookChapters, string, error) {
	return model.Book{Title: "Fog <i>&", Narrators: []string{"<script>Eve"}, Date: "2004"}, f.chapters, "", f.err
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

// Chapters taken from Audible are the marked choice beside those of
// MusicBrainz, and stay when the page is sent as it is.
func TestArrivalReleaseChapters(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	mb := &fakeBrainz{}
	a.askBoth(t, mb)

	const two = "auto/Audiobooks/Two"
	for _, name := range []string{"1.mp3", "2.mp3"} {
		testkit.Audio(t, filepath.Join(a.inbox, two, name), model.Tags{"ALBUM": {"Two"}, "ARTIST": {"Ann"}})
	}
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	found, err := a.books.Arrival(two)
	if err != nil {
		t.Fatal(err)
	}
	mb.chapters = model.BookChapters{Length: found.Length, Chapters: []model.Chapter{{Title: "Night"}}}

	// send takes the page as it shows, with these changes.
	send := func(what string, change url.Values) {
		t.Helper()
		body := a.page(t, arrivalAt("", two), `id="buch"`)
		form := url.Values{}
		for _, m := range append(formInput.FindAllStringSubmatch(body, -1), formText.FindAllStringSubmatch(body, -1)...) {
			if !strings.Contains(m[0], `type="radio"`) || strings.Contains(m[3], "checked") {
				form.Set(m[1], html.UnescapeString(m[2]))
			}
		}
		maps.Copy(form, change)
		if status := post(t, a.server, "/eingang/hoerbuch/"+what, form, "same-origin"); status != http.StatusSeeOther {
			t.Fatalf("%s: %d", what, status)
		}
		for found, err := a.books.Arrival(two); err == nil && found.Asking; found, err = a.books.Arrival(two) {
			time.Sleep(time.Millisecond)
		}
	}

	send("holen", url.Values{"treffer": {"B000000002"}})
	send("uebernehmen", url.Values{"angebot": {"B000000002"}, "aus.chapters": {"audible"}})
	send("holen", url.Values{"release": {releaseID}})
	body := a.page(t, arrivalAt("", two), `name="aus.chapters" value="kept" checked> Übernommen: Audible`, `name="aus.chapters" value="musicbrainz">`)
	if strings.Contains(body, `name="aus.chapters" value=""`) {
		t.Error("the chapters of the files as a third choice")
	}

	send("uebernehmen", url.Values{"angebot": {releaseID}})
	if found, err = a.books.Arrival(two); err != nil {
		t.Fatal(err)
	}
	if found.Chosen == nil || found.Chosen.Service != model.FromAudible || len(found.Chosen.Chapters) != 2 {
		t.Errorf("%+v", found.Chosen)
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
	a.page(t, fog, "nicht zu erreichen oder gestört (MusicBrainz)")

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

// The cover that comes with a release is named as the archive's, offered,
// taken and in the preview.
func TestArrivalReleaseCover(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	mb := &fakeBrainz{front: testkit.Cover(t)}
	a.askBoth(t, mb)
	fog, form := arrivalAt("", fogArrival), fogForm()
	form.Set("release", releaseID)
	a.send(t, "holen", form)
	body := a.page(t, fog, `name="aus.cover" value="musicbrainz"`, "Cover Art Archive</span>")
	if strings.Contains(body, `src="https:`) {
		t.Error("a picture from elsewhere")
	}

	form = a.window(t)
	form.Set("angebot", releaseID)
	form.Set("aus.cover", "musicbrainz")
	a.send(t, "uebernehmen", form)
	a.page(t, fog, "Übernommen: Cover Art Archive")
}

// A chosen cover of Audible is the one button marked at an offer of the
// archive, and the page sent as it is keeps picture and source.
func TestArrivalKeptCover(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.askBoth(t, &fakeBrainz{front: testkit.Cover(t)})
	shop.book.Cover, shop.cover = "https://m.example/f.jpg", append(testkit.Cover(t), "audible"...)
	fog, form := arrivalAt("", fogArrival), fogForm()
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	form = a.window(t)
	form.Set("angebot", "B000000002")
	form.Set("aus.cover", "audible")
	a.send(t, "uebernehmen", form)
	kept := a.wanted(t).Cover

	form = a.window(t)
	form.Set("release", releaseID)
	a.send(t, "holen", form)
	body := a.page(t, fog, `name="aus.cover" value="kept" checked> Übernommen: Audible`)
	marked := regexp.MustCompile(`name="aus\.cover" value="[^"]*" checked`).FindAllString(body, -1)
	if len(marked) != 1 {
		t.Errorf("marked: %q", marked)
	}

	form = a.window(t)
	form.Set("angebot", releaseID)
	a.send(t, "uebernehmen", form) // as the page shows it
	if got := a.wanted(t); kept == "" || got.Cover != kept || got.CoverBy != model.FromAudible {
		t.Errorf("%q became %q of %q", kept, got.Cover, got.CoverBy)
	}
}
