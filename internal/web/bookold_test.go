package web_test

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// took has fog looked up and takes cover or chapters from the answer.
func (a arrivals) took(t *testing.T, what string) {
	t.Helper()
	form := a.window(t)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	form = a.window(t)
	form.Set("angebot", "B000000002")
	form.Set("aus."+what, "audible")
	a.send(t, "uebernehmen", form)
}

// own presses the button that gives the cover of the files back.
func (a arrivals) own(t *testing.T, page url.Values) (status int, body string) {
	t.Helper()
	page.Set("was", "cover")
	return postBody(t, a.server, "/eingang/hoerbuch/eigenes", page)
}

// An older page does not take back what another window chose since, and says
// so; a page that names nothing it showed takes nothing back either.
func TestArrivalOwnOldPage(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	shop.book.Cover, shop.cover = "https://m.example/1.jpg", testkit.Cover(t)
	a.took(t, "cover")
	old := a.window(t)
	shop.book.Cover, shop.cover = "https://m.example/2.jpg", append(testkit.Cover(t), '2')
	a.took(t, "cover")
	newer := a.wanted(t).Cover

	if status, body := a.own(t, old); status != http.StatusConflict || !strings.Contains(body, "nicht mehr die, die diese Seite zeigte") || a.wanted(t).Cover != newer {
		t.Errorf("an old page: %d, cover %q", status, a.wanted(t).Cover)
	}
	bare := a.window(t)
	bare.Del("gesehen")
	if status, _ := a.own(t, bare); status != http.StatusConflict || a.wanted(t).Cover != newer {
		t.Errorf("a page that names nothing: %d, cover %q", status, a.wanted(t).Cover)
	}

	page := a.window(t)
	for range 2 { // a double click is no failure
		if a.own(t, page); a.wanted(t).Cover != "" {
			t.Fatal("still there")
		}
	}
	if status, _ := postLocation(t, a.server, "/eingang/hoerbuch/eigenes", page); status != http.StatusSeeOther {
		t.Errorf("pressed twice: %d", status)
	}
}

// Another picture at the same address is another cover: a page has its own
// address for it, the preview of the first stays with the first, and an old
// page cannot choose what it did not show.
func TestArrivalSameAddress(t *testing.T) {
	picture := regexp.MustCompile(`src="(/eingang/hoerbuch/cover\?[^"]*bild=[^"]+)"`)
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	shop.book.Cover, shop.cover = "https://m.example/1.jpg", testkit.Cover(t)
	a.took(t, "cover")
	first := picture.FindStringSubmatch(a.page(t, arrivalAt("", fogArrival)))[1]
	form := a.window(t)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	old := a.window(t)

	shop.cover = append(testkit.Cover(t), '2')
	a.send(t, "holen", form)
	body := a.page(t, arrivalAt("", fogArrival))
	if found := picture.FindAllStringSubmatch(body, -1); len(found) != 2 || found[0][1] == found[1][1] || found[1][1] != first {
		t.Errorf("one address for two pictures: %q", found)
	}
	old.Set("angebot", "B000000002")
	old.Set("aus.cover", "audible")
	if status, _ := postBody(t, a.server, "/eingang/hoerbuch/uebernehmen", old); status != http.StatusConflict {
		t.Errorf("a picture the page did not show: %d", status)
	}
}

// The texts of an offer may be others too when Audible is asked again.
func TestArrivalOtherOffer(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	shop := a.ask(t)
	form := a.window(t)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	old := a.window(t)
	shop.book.Narrators = []string{"Di Roe"}
	a.send(t, "holen", form)
	old.Set("angebot", "B000000002")
	if status, _ := postBody(t, a.server, "/eingang/hoerbuch/uebernehmen", old); status != http.StatusConflict {
		t.Errorf("narrators the page did not show: %d, %q", status, a.wanted(t).Narrators)
	}
}

// "Take in" pressed twice is one import and no failure.
func TestArrivalStoreTwice(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.send(t, "vorschau", fogForm())
	a.idle(fogArrival)
	form := a.window(t)
	found, err := a.books.Arrival(fogArrival)
	if err != nil || found.Change == nil {
		t.Fatal(err, found.Failed)
	}
	form.Set("change", strconv.FormatInt(found.Change.ID, 10))
	end := make(chan struct{})
	if err := a.queue.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { <-end; return nil }}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if status, to := postLocation(t, a.server, "/eingang/hoerbuch/einlagern", form); status != http.StatusSeeOther || to != "/eingang" {
			t.Errorf("press %d: %d %s", i+1, status, to)
		}
	}
	id := form.Get("change")
	form.Set("change", "99")
	if status, _ := postBody(t, a.server, "/eingang/hoerbuch/einlagern", form); status != http.StatusConflict {
		t.Errorf("another preview: %d", status)
	}
	close(end)
	a.idle(fogArrival)
	form.Set("change", id) // it is on the shelf by now
	if status, to := postLocation(t, a.server, "/eingang/hoerbuch/einlagern", form); status != http.StatusSeeOther || to != "/eingang" {
		t.Errorf("taken in already: %d %s", status, to)
	}
}

// A book that left the inbox some other way was not taken in, and every button
// of its old page says so.
func TestArrivalGone(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.send(t, "vorschau", fogForm())
	found := a.idle(fogArrival)
	if found.Change == nil {
		t.Fatal(found.Failed)
	}
	form := a.window(t)
	if err := os.Rename(filepath.Join(a.inbox, fogArrival), filepath.Join(a.inbox, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if err := a.books.Pass(t.Context(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	form.Set("change", strconv.FormatInt(found.Change.ID, 10))
	bare := url.Values{"folder": {fogArrival}, "change": form["change"]}
	for button, sent := range map[string]url.Values{"einlagern": form, "einlagern ": bare, "vorschau": form, "speichern": form, "abbrechen": form, "holen": form, "eigenes": form} {
		status, to := postLocation(t, a.server, "/eingang/hoerbuch/"+strings.TrimSpace(button), sent)
		if status != http.StatusSeeOther || to != "/eingang?buch=weg" {
			t.Errorf("%s: %d %s", button, status, to)
		}
	}
	a.page(t, "/eingang?buch=weg", "liegt nicht mehr im Eingang")
}

// Only a press that sends no changes is one too many: what was typed into the
// page of a book that is taken in or gone is not kept, and that is said.
func TestArrivalLost(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.send(t, "vorschau", fogForm())
	found := a.idle(fogArrival)
	if found.Change == nil {
		t.Fatal(found.Failed)
	}
	form := a.window(t)
	form.Set("change", strconv.FormatInt(found.Change.ID, 10))
	a.send(t, "einlagern", form)
	a.idle(fogArrival)

	form.Set("titel", "Another")
	for button, want := range map[string]string{"einlagern": "eingelagert", "vorschau": "weg-eingaben"} {
		sent := url.Values{}
		maps.Copy(sent, form)
		if button != "einlagern" {
			sent.Del("change") // only that button sends it
		}
		if status, to := postLocation(t, a.server, "/eingang/hoerbuch/"+button, sent); status != http.StatusSeeOther || to != "/eingang?buch="+want {
			t.Errorf("%s: %d %s", button, status, to)
		}
		a.page(t, "/eingang?buch="+want, "nicht gespeichert")
	}
}
