package web_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// fakeAudible has one book, or fails.
type fakeAudible struct {
	book  model.Book
	err   error
	cover []byte
	hold  chan struct{} // a search waits for it, if not nil
}

func (f *fakeAudible) Search(context.Context, string, string, string) ([]model.Book, error) {
	if f.hold != nil {
		<-f.hold
	}
	return []model.Book{f.book}, f.err
}

func (f *fakeAudible) Amazon(context.Context, string) ([]byte, error) { return f.cover, nil }

func (f *fakeAudible) Chapters(context.Context, string, string) ([]model.Chapter, time.Duration, error) {
	return []model.Chapter{{Title: "<b>Dawn"}, {Start: time.Second, Title: "Dusk"}}, 2 * time.Second, nil
}

func (f *fakeAudible) Book(context.Context, string, string) (model.Book, error) { return f.book, f.err }

// ask lets the books ask it.
func (a arrivals) ask(t *testing.T) *fakeAudible {
	t.Helper()
	return a.askBoth(t, nil)
}

// askBoth is ask with MusicBrainz beside it.
func (a arrivals) askBoth(t *testing.T, mb books.MusicBrainz) *fakeAudible {
	t.Helper()
	shop := &fakeAudible{book: model.Book{ASIN: "B000000002", Title: "Fog <i>&", Authors: []string{"Lee, Ann"}, Narrators: []string{"<script>Eve"},
		Series: []model.BookSeries{{Name: "Weather", Part: "1"}}, Date: "2021-05-24", Language: "german", Length: 3 * time.Hour}}
	asks := jobs.New()
	brainz, _ := mb.(*fakeBrainz)
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: a.joiner, Asks: asks, Audible: shop, Audnexus: shop, MusicBrainz: mb,
		Covers: fakeCovers{shop, brainz}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { asks.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !asks.Serving() {
		time.Sleep(time.Millisecond)
	}
	return shop
}

// send posts the form and waits for the answer of Audible.
func (a arrivals) send(t *testing.T, what string, form url.Values) (to string) {
	t.Helper()
	status, to := postLocation(t, a.server, "/eingang/hoerbuch/"+what, form)
	if status != http.StatusSeeOther {
		t.Fatalf("%s: %d", what, status)
	}
	for {
		if found, err := a.books.Arrival(fogArrival); err != nil || !found.Asking {
			return to
		}
		time.Sleep(time.Millisecond)
	}
}

// Search, choice, fields: what Audible says is shown as text, with its length
// beside that of the files, and only what was marked gets into the fields.
func TestArrivalAudible(t *testing.T) {
	a := newArrivals(t)
	if strings.Contains(a.page(t, arrivalAt("", fogArrival)), `id="audible"`) {
		t.Error("offered while nothing is asked")
	}
	a.serve(t)
	a.ask(t)
	fog := arrivalAt("", fogArrival)
	form := fogForm()
	form.Set("sprecher", "") // as the files: not changed by the owner
	if to := a.send(t, "suchen", form); to != fog+"#audible" {
		t.Error(to)
	}
	body := a.page(t, fog, "Fog &lt;i&gt;&amp;", "&lt;script&gt;Eve", "Weather · 1", ">2021<", "3:00:00", ":59 länger", `name="treffer" value="B000000002"`)
	if strings.Contains(body, "<script>Eve") || strings.Contains(body, `name="aus.`) {
		t.Error("foreign HTML, or a choice before a hit is chosen")
	}

	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	body = a.page(t, fog, `name="aus.title" value="audible"`, `name="angebot" value="B000000002"`, "Laut Audible dauert dieses Buch 3:00:00")
	if got := strings.Count(body, `value="audible" checked`); got == 0 || got == strings.Count(body, `value="audible"`) {
		t.Errorf("%d fields marked: not those entered by hand, but the others", got)
	}

	form = a.window(t)
	form.Set("angebot", "B000000009")
	if status := post(t, a.server, "/eingang/hoerbuch/uebernehmen", form, "same-origin"); status != http.StatusConflict {
		t.Errorf("an older answer: %d", status)
	}
	form.Set("angebot", "B000000002")
	form.Set("aus.narrators", "audible")
	form.Set("aus.title", "")
	a.send(t, "uebernehmen", form)
	found, err := a.books.Arrival(fogArrival)
	if err != nil {
		t.Fatal(err)
	}
	if got := found.Wanted(); got.Title != "Fog" || got.Narrators[0] != "<script>Eve" || got.ASIN != "B000000001" {
		t.Errorf("%+v", got)
	}
}

// The cover shown is Kontor's copy; taken, the preview names it, and the
// owner can go back.
func TestArrivalAudibleCover(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	const address = "https://m.example/f.jpg?a&b"
	shop.book.Cover, shop.cover = address, testkit.Cover(t)
	fog, form := arrivalAt("", fogArrival), fogForm()
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	body := a.page(t, fog, `name="aus.cover" value="audible"`, "bild="+fmt.Sprintf("%x", sha256.Sum256(shop.cover)))
	if strings.Contains(body, `src="https:`) || strings.Contains(body, `name="aus.chapters"`) {
		t.Error("a picture from elsewhere, or chapters for a finished m4b")
	}
	copied := "/eingang/hoerbuch" + "/cover?" + url.Values{"folder": {fogArrival}, "bild": {fmt.Sprintf("%x", sha256.Sum256(shop.cover))}}.Encode()
	a.page(t, copied)

	form = a.window(t)
	form.Set("angebot", "B000000002")
	form.Set("aus.cover", "audible")
	a.send(t, "uebernehmen", form)
	if status := post(t, a.server, "/eingang/hoerbuch"+"/vorschau", form, "same-origin"); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if found := a.idle(fogArrival); found.Change == nil {
		t.Fatal(found.Failed)
	}
	a.page(t, fog, "Lee, Ann/Fog/cover.jpg", "Von Audible übernommen", "Cover der Dateien nehmen")

	form = a.window(t)
	form.Set("was", "cover")
	a.send(t, "eigenes", form)
	if strings.Contains(a.page(t, fog), "Von Audible übernommen") {
		t.Error("still there")
	}
	if status, _ := get(t, a.server, copied, "de"); status != http.StatusNotFound {
		t.Errorf("the copy: %d", status)
	}
}

// Each reason has its text, in both languages.
func TestArrivalUnasked(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	fog := arrivalAt("", fogArrival)

	shop.err = errors.New("dial tcp: <no> route")
	a.send(t, "suchen", fogForm())
	if body := a.page(t, fog, "nicht zu erreichen", "von Hand"); strings.Contains(body, "dial tcp") {
		t.Error("an error of the program on the page")
	}
	none := fogForm()
	none.Set("titel", "")
	none.Set("autoren", "")
	none.Set("asin", "B1")
	for what, text := range map[string]string{"suchen": "braucht es einen Autor", "holen": "zehn Buchstaben"} {
		a.page(t, a.send(t, what, none), text)
	}
	for _, lang := range []i18n.Lang{"de", "en"} {
		for _, key := range []string{"failed.busy", "failed.answer", "failed.unknown", "failed.away", "failed.picture", "not.worte", "not.asin", "field.title", "field.authors",
			"field.narrators", "field.series", "field.year", "field.asin", "field.language", "field.about"} {
			if i18n.T(lang, "arrival.data."+key) == "arrival.data."+key {
				t.Errorf("%s: no text for %s", lang, key)
			}
		}
	}
}
