package web_test

import (
	"net/url"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// stepsOf is the list of next steps of a row where nothing was found.
func stepsOf(t *testing.T, page string) string {
	t.Helper()
	_, list, found := strings.Cut(page, `<ol class="entry-steps">`)
	list, _, closed := strings.Cut(list, "</ol>")
	if !found || !closed {
		t.Fatalf("no steps:\n%s", page)
	}
	return list
}

// Where nothing is found a row offers at most three steps in plain words, the
// easiest first, and folds the rest away (Q2-24).
func TestInboxNothingSteps(t *testing.T) {
	server := foundInbox(t)
	page := pageHas(t, server, "Nichts gefunden")
	steps := stepsOf(t, page)

	if n := strings.Count(steps, "<li>"); n != 3 {
		t.Errorf("%d steps:\n%s", n, steps)
	}
	order := []string{`action="/eingang/suchen-alle"`, `name="other"`, `name="lane" value="bootleg"`}
	at := -1
	for _, want := range order {
		next := strings.Index(steps, want)
		if next <= at {
			t.Errorf("%q missing or out of order:\n%s", want, steps)
		}
		at = next
	}
	for _, unwanted := range []string{"Nenne die Ausgabe", `action="/eingang/eintragen"`, `action="/eingang/quelle"`} {
		if strings.Contains(steps, unwanted) {
			t.Errorf("among the steps: %q", unwanted)
		}
	}
	// Nothing is taken away, only folded.
	_, more, _ := strings.Cut(page, "Weitere Möglichkeiten")
	for _, want := range []string{`action="/eingang/eintragen"`, `action="/eingang/quelle"`} {
		if !strings.Contains(more, want) {
			t.Errorf("not behind the fold: %q", want)
		}
	}

	// The search and the own tags are what the list's buttons do for many.
	if got := post(t, server, "/eingang/suchen-alle", url.Values{"pick": {"0:preview/Odd"}}, "same-origin"); got != 303 {
		t.Errorf("search again: %d", got)
	}
}

// What has to be set up for further sources is folded away.
func TestEntrySetupFolded(t *testing.T) {
	server := foundInbox(t)
	sent(t, server, "/eingang/eintragen", url.Values{"folder": {"preview/Odd"}})
	const page = "/eingang/eintragen?folder=preview%2FOdd"
	body := pageHas(t, server, "Nichts gefunden")
	for range 500 {
		if _, body = get(t, server, page, "de"); strings.Contains(body, "KONTOR_DISCOGS_TOKEN") {
			break
		}
	}
	before, _, _ := strings.Cut(body, "Weitere Quellen einrichten")
	for _, hidden := range []string{"KONTOR_DISCOGS_TOKEN", "Lesezeichen"} {
		if strings.Contains(before, hidden) {
			t.Errorf("open on the page: %q", hidden)
		}
	}
	if !strings.Contains(body, "Weitere Quellen einrichten") {
		t.Errorf("no fold:\n%s", body)
	}
}

// A book Kontor holds back the owner can store all the same: the page says how.
func TestArrivalHeldSelf(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	held := func(why model.BookHeld) string {
		err := repos.NewWaitingBooks(a.db).Change(fogArrival, func(book *model.WaitingBook) error { book.Auto = &model.BookAuto{Held: why}; return nil })
		if err != nil {
			t.Fatal(err)
		}
		return a.page(t, arrivalAt("", fogArrival), "Noch nicht eingelagert")
	}
	const self = "Du kannst es selbst einlagern"
	if body := held(model.HeldASIN); !strings.Contains(body, self) {
		t.Error("no way said without the number")
	}
	if body := held(model.HeldTried); strings.Contains(body, self) {
		t.Error("said for a book tried before")
	}
}
