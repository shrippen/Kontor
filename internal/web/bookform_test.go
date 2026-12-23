package web_test

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

var (
	formInput = regexp.MustCompile(`<input[^>]*? name="([^"]+)" value="([^"]*)"([^>]*)>`)
	formText  = regexp.MustCompile(`(?s)<textarea[^>]* name="([^"]+)"[^>]*>\n?(.*?)</textarea>`)
)

// window opens the page of fog and returns what its form would send.
func (a arrivals) window(t *testing.T) url.Values {
	t.Helper()
	body := a.page(t, arrivalAt("", fogArrival), `id="buch"`)
	form := url.Values{}
	for _, m := range append(formInput.FindAllStringSubmatch(body, -1), formText.FindAllStringSubmatch(body, -1)...) {
		if strings.Contains(m[0], `type="radio"`) && !strings.Contains(m[3], "checked") {
			continue
		}
		form.Set(m[1], strings.ReplaceAll(html.UnescapeString(m[2]), "\n", "\r\n"))
	}
	return form
}

func (a arrivals) wanted(t *testing.T) model.Book {
	t.Helper()
	found, err := a.books.Arrival(fogArrival)
	if err != nil {
		t.Fatal(err)
	}
	return found.Wanted()
}

// An older page sends all fields, but only what the owner changed there counts.
func TestArrivalTwoWindows(t *testing.T) {
	for _, what := range []string{"suchen", "holen", "uebernehmen", "vorschau"} {
		a := newArrivals(t)
		a.serve(t)
		a.ask(t)
		first := a.window(t)
		first.Set("treffer", "B000000002")
		a.send(t, "holen", first)
		old, first := a.window(t), a.window(t)
		first.Set("sprecher", "Bob Ray")
		first.Set("reihe", "Rain")
		first.Set("jahr", "2001")
		a.send(t, "suchen", first)
		if what == "uebernehmen" { // the search settled the offer
			first.Set("treffer", "B000000002")
			a.send(t, "holen", first)
		}

		old.Set("teil", "7")
		old.Set("jahr", "2002") // both changed it: the later counts
		old.Set("treffer", "B000000002")
		old.Set("angebot", "B000000002")
		for name := range old {
			if strings.HasPrefix(name, "aus.") {
				old.Del(name)
			}
		}
		a.send(t, what, old)
		got := a.wanted(t)
		if strings.Join(got.Narrators, ";") != "Bob Ray" || got.Date != "2002" || len(got.Series) != 1 || got.Series[0] != (model.BookSeries{Name: "Rain", Part: "7"}) {
			t.Errorf("%s: narrators %q, year %q, series %+v", what, got.Narrators, got.Date, got.Series)
		}
		a.idle(fogArrival)
	}
}

// The files got other tags since the page was opened: what it showed then is
// nothing the owner said.
func TestArrivalNewTags(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	old := a.window(t)
	testkit.Audio(t, filepath.Join(a.inbox, fogArrival, "b.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Di Roe"}, "DATE": {"1999"}})
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a.send(t, "suchen", old)
	if got := a.wanted(t); got.Date != "1999" || strings.Join(got.Authors, ";") != "Di Roe" {
		t.Errorf("authors %q, year %q", got.Authors, got.Date)
	}
}

// What is typed while Audible is asked, or files are joined, survives the
// look at the answer: that is a button of the form.
func TestArrivalTypedMeanwhile(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	shop.hold = make(chan struct{})
	if status := post(t, a.server, "/eingang/hoerbuch/suchen", a.window(t), "same-origin"); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	body := a.page(t, arrivalAt("", fogArrival), "Audible wird gefragt")
	if n := strings.Count(body, `formaction="/eingang/hoerbuch/speichern"`); n < 2 {
		t.Errorf("%d buttons that keep the fields", n)
	}
	form := a.window(t)
	form.Set("beschreibung", "Typed.\r\n\r\nLong.")
	if status := post(t, a.server, "/eingang/hoerbuch/speichern", form, "same-origin"); status != http.StatusSeeOther {
		t.Errorf("save: %d", status)
	}
	close(shop.hold)
	if got := a.wanted(t).Description; got != "Typed.\n\nLong." {
		t.Errorf("%q", got)
	}
}

// A preview and a search at once, of different fields: the preview that stands
// is of the fields that stand.
func TestArrivalAtOnce(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	for range 30 {
		var both sync.WaitGroup
		for what, title := range map[string]string{"vorschau": "Preview", "suchen": "Search"} {
			form := fogForm()
			form.Set("titel", title)
			both.Go(func() { post(t, a.server, "/eingang/hoerbuch/"+what, form, "same-origin") })
		}
		both.Wait()
		found := a.idle(fogArrival)
		if found.Change != nil && found.Change.Title != found.Wanted().Title {
			t.Fatalf("a preview of %q, the fields say %q", found.Change.Title, found.Wanted().Title)
		}
		for found.Asking {
			time.Sleep(time.Millisecond)
			found = a.idle(fogArrival)
		}
	}
}

// Taking what is there already is no change: the preview stays. So does what
// was typed when a request is refused, and "take in" does not go past it.
func TestArrivalKeepsTyped(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	form := fogForm()
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	a.send(t, "vorschau", a.window(t))
	plan := a.idle(fogArrival).Plan
	form = a.window(t)
	form.Set("angebot", "B000000002")
	for name := range form {
		if strings.HasPrefix(name, "aus.") {
			form.Set(name, "")
		}
	}
	a.send(t, "uebernehmen", form)
	found := a.idle(fogArrival)
	if plan == 0 || found.Plan != plan {
		t.Errorf("preview %d became %d", plan, found.Plan)
	}

	form = a.window(t)
	form.Set("beschreibung", "Typed.")
	form.Set("change", "1")
	if found.Change != nil {
		form.Set("change", strconv.FormatInt(found.Change.ID, 10))
	}
	a.send(t, "einlagern", form)
	if got := a.wanted(t).Description; got != "Typed." {
		t.Errorf("take in with an old preview: %q", got)
	}

	form = a.window(t)
	form.Set("beschreibung", "More.")
	form.Set("jahr", "soon")
	if status := post(t, a.server, "/eingang/hoerbuch/vorschau", form, "same-origin"); status != http.StatusBadRequest {
		t.Errorf("a wrong year: %d", status)
	}
	if got := a.wanted(t); got.Description != "More." || got.Date != "soon" {
		t.Errorf("after a wrong year: %q %q", got.Description, got.Date)
	}
	form = a.window(t)
	form.Set("beschreibung", "Late.")
	form.Set("angebot", "B000000003")
	if status := post(t, a.server, "/eingang/hoerbuch/uebernehmen", form, "same-origin"); status != http.StatusConflict {
		t.Errorf("an old offer: %d", status)
	}
	if got := a.wanted(t).Description; got != "Late." {
		t.Errorf("after an old offer: %q", got)
	}
}

// Without what the page showed nobody can tell what was changed.
func TestArrivalFormLacks(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	for _, what := range []string{"suchen", "holen", "uebernehmen", "vorschau", "speichern"} {
		for _, name := range []string{"war.reihe", "reihe"} {
			form := a.window(t)
			form.Del(name)
			if status := post(t, a.server, "/eingang/hoerbuch/"+what, form, "same-origin"); status != http.StatusBadRequest {
				t.Errorf("%s without %s: %d", what, name, status)
			}
		}
	}
}

// What no browser sends back as it came is no change either.
func TestArrivalOddText(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.ask(t)
	file := filepath.Join(a.inbox, fogArrival, "b.m4b")
	testkit.Audio(t, file, model.Tags{"ALBUM": {" Fog\r\n  at\tsea "}, "ARTIST": {"Ann"}, "COMMENT": {"\n One\r\rtwo\x01 \r\n"}})
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a.send(t, "suchen", a.window(t))
	if found, err := a.books.Arrival(fogArrival); err != nil || found.Draft != nil {
		t.Errorf("%v, a draft %+v", err, found.Draft)
	}
}
