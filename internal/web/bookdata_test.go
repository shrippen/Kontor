package web_test

import (
	"context"
	"errors"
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
)

// fakeAudible has one book, or fails.
type fakeAudible struct {
	book model.Book
	err  error
	hold chan struct{} // a search waits for it, if not nil
}

func (f *fakeAudible) Search(context.Context, string, string, string) ([]model.Book, error) {
	if f.hold != nil {
		<-f.hold
	}
	return []model.Book{f.book}, f.err
}

func (f *fakeAudible) Book(context.Context, string, string) (model.Book, error) { return f.book, f.err }

// ask lets the books ask it.
func (a arrivals) ask(t *testing.T) *fakeAudible {
	t.Helper()
	shop := &fakeAudible{book: model.Book{ASIN: "B000000002", Title: "Fog <i>&", Authors: []string{"Lee, Ann"}, Narrators: []string{"<script>Eve"},
		Series: []model.BookSeries{{Name: "Weather", Part: "1"}}, Date: "2021-05-24", Language: "german", Length: 3 * time.Hour}}
	asks := jobs.New()
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: a.joiner, Asks: asks, Audible: shop, Audnexus: shop})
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
	for what, text := range map[string]string{"suchen": "braucht es oben einen Autor", "holen": "zehn Buchstaben"} {
		a.page(t, a.send(t, what, none), text)
	}
	for _, lang := range []i18n.Lang{"de", "en"} {
		for _, key := range []string{"failed.busy", "failed.answer", "failed.unknown", "failed.away", "not.worte", "not.asin", "field.title", "field.authors",
			"field.narrators", "field.series", "field.year", "field.asin", "field.language", "field.about"} {
			if i18n.T(lang, "arrival.data."+key) == "arrival.data."+key {
				t.Errorf("%s: no text for %s", lang, key)
			}
		}
	}
}
