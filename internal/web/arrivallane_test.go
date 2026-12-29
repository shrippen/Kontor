package web_test

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

// A book moves to preview after a question, not before, and its page there says
// that nothing is stored by itself.
func TestArrivalLane(t *testing.T) {
	a := newArrivals(t)
	a.serve(t)
	a.page(t, arrivalAt("", fogArrival), "Nach „Mit Vorschau (preview)“ verschieben")
	form := url.Values{"folder": {fogArrival}, "lane": {model.LanePreview}}
	moved := filepath.Join(a.inbox, "preview/Audiobooks/#1 Fog?")

	status := post(t, a.server, "/eingang/hoerbuch/verschieben", form, "same-origin")
	if _, err := os.Stat(moved); status != 200 || err == nil {
		t.Fatal("moved unasked", status)
	}
	form.Set("confirm", "1")
	if status = post(t, a.server, "/eingang/hoerbuch/verschieben", form, "same-origin"); status != 303 {
		t.Fatal(status)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if _, err := a.books.Arrival(fogArrival); errors.Is(err, books.ErrNoBook) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not moved")
		}
	}
	a.page(t, arrivalAt("", "preview/Audiobooks/#1 Fog?"), "Unter „Mit Vorschau“ (preview) lagert Kontor nichts selbst ein.", "Nach „Von selbst (auto)“ verschieben")
}

// Taking a move from auto to preview back asks with a word about auto, where a
// sure book is stored by itself; the other way round there is none.
func TestArrivalLaneBack(t *testing.T) {
	const note = "Unter „Von selbst“ (auto) lagert Kontor ein sicheres Buch ohne Rückfrage ein."
	for change, c := range []struct {
		folder, lane string
		says         bool
	}{{fogArrival, model.LanePreview, true}, {"preview/Audiobooks/#1 Fog?", model.LaneAuto, false}} {
		a := newArrivals(t)
		a.serve(t)
		a.withHistory(t)
		a.moveLane(t, fogArrival, model.LanePreview)
		if c.lane == model.LaneAuto {
			a.moveLane(t, c.folder, c.lane)
		}
		path := fmt.Sprintf("/verlauf/%d/zuruecknehmen", change+1)
		status, body := postBody(t, a.server, path, url.Values{})
		if status != 200 || strings.Contains(body, note) != c.says {
			t.Errorf("to %s: %d, note %v:\n%s", c.lane, status, !c.says, body)
		}
	}
}

// moveLane moves a book to the other lane and waits until it is there.
func (a arrivals) moveLane(t *testing.T, folder, lane string) {
	t.Helper()
	a.page(t, arrivalAt("", folder), "Nach „"+i18n.T(i18n.German, "lane."+lane)+"“ verschieben")
	form := url.Values{"folder": {folder}, "lane": {lane}, "confirm": {"1"}}
	if status := post(t, a.server, "/eingang/hoerbuch/verschieben", form, "same-origin"); status != 303 {
		t.Fatal(status)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if _, err := a.books.Arrival(folder); errors.Is(err, books.ErrNoBook) {
			return
		}
		if time.Now().After(end) {
			t.Fatal("not moved")
		}
	}
}

// withHistory gives the server a history that can take back what the books do.
func (a *arrivals) withHistory(t *testing.T) {
	t.Helper()
	const name = "Novels & Plays"
	server, in := serveInbox(t, a.db, library.New(repos.NewAlbums(a.db), repos.NewMark(a.db), a.music, rules(t)), a.music, nil)
	libraries[in][name] = change.New(repos.NewChanges(a.db).Of(name), repos.NewMark(a.db).Of(name), apply.New(a.novels, apply.Writable), a.novels)
	watching(t, in)
	until(t, queues[in].Serving)
	a.server = server
}
