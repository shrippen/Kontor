package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/repos"
)

const (
	coverButtons = `[...document.querySelectorAll(".cover-wall button.cover")]`
	coversOn     = coverButtons + `.filter((c) => c.getAttribute("aria-pressed") === "true").length`
)

func isPick(r *http.Request) bool { return r.Method == http.MethodPost && r.URL.Path == "/auswahl" }

// keptCount waits until the server has kept so many albums as picked.
func keptCount(t *testing.T, d *sql.DB, want int) {
	t.Helper()
	got := -1
	for range 100 {
		folders, err := repos.NewAlbums(d).Picked()
		if err != nil {
			t.Fatal(err)
		}
		if got = len(folders); got == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("%d kept, want %d", got, want)
}

// With Shift all albums of a page come in one form, with names as long as they are.
func TestPickWholePage(t *testing.T) {
	server, _ := wallSite(t, 2)
	form := url.Values{"wie": {"dazu"}}
	for i := range 96 {
		form.Add("album", fmt.Sprintf("Die Ärzte/[1960] Das ist nicht die ganze Wahrheit, aber fast %d", i))
	}
	if status, _ := postLocation(t, server, "/auswahl?auswahl=1", form); status != http.StatusSeeOther {
		t.Errorf("a whole page: %d", status)
	}
}

// The last of the picked let go, the page is the wall again, and so is what a
// search finds.
func TestPickLeavesPicked(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	postLocation(t, server, "/auswahl?auswahl=1", url.Values{"wie": {"dazu"}, "album": {"A/001"}})
	b := signedIn(t, server, "/bibliothek?nur=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	b.wait(foundNow + ` === "12 Alben" && !location.search.includes("nur=")`)
	keptCount(t, d, 0)
	b.focusSearch()
	b.typeText("alpha")
	b.wait(foundNow + ` === "6 Alben"`)
	b.noErrors()
}

// Clicks are sent at once: none is lost with the page that is left.
func TestPickThenLeave(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	asked, release := holdFirst(t, server, isPick)
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(coverButtons + `.slice(0, 4).forEach((c) => c.click())`)
	awaited(t, asked)
	b.eval(`location.href = "/ueber"`)
	b.wait(`location.pathname === "/ueber"`)
	release()
	keptCount(t, d, 4)
}

// An answer that comes late does not take the place of a newer search.
func TestPickLateAnswer(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	asked, release := holdFirst(t, server, isPick)
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	awaited(t, asked)
	b.focusSearch()
	b.typeText("alpha")
	b.wait(foundNow + ` === "6 Alben"`)
	release()
	keptCount(t, d, 1)
	time.Sleep(settle)
	b.wait(foundNow + ` === "6 Alben" && ` + coverButtons + `.length === 6`)
	b.noErrors()
}

// What could not be kept is as it was, however often it was clicked, and the
// page goes on saying so.
func TestPickFails(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 12)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPick(r) {
			http.Error(w, "gone", http.StatusBadGateway)
			return
		}
		inner.ServeHTTP(w, r)
	})
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	b.eval(coverButtons + `[0].click()`)
	b.wait(`!document.querySelector("[data-live-lost]").hidden && ` + coversOn + ` === 0`)
	time.Sleep(settle)
	b.wait(`!document.querySelector("[data-live-lost]").hidden`)
}

// J leads to the covers while picking too, and the genres that were open stay
// so over a search, with the focus on the same one.
func TestPickKeysAndGenres(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 12)
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.wait(`document.readyState === "complete"`)
	b.stroke("j", 74, "j", false)
	b.wait(`document.activeElement.matches("button.cover")`)

	b.focusSearch()
	const jazz = `[...document.querySelectorAll("#filter a")].find((a) => a.textContent.toLowerCase().startsWith("jazz"))`
	b.typeText("alpha")
	b.eval(jazz + `.focus()`)
	b.wait(foundNow + ` === "6 Alben"`)
	b.wait(`document.activeElement === ` + jazz)
	b.noErrors()
}

func TestGenresStayOpen(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	var all []string
	for i := range 12 {
		all = append(all, fmt.Sprintf("Kind %d", i))
	}
	if _, err := d.Exec("UPDATE albums SET genre = ?", strings.Join(all, "; ")); err != nil {
		t.Fatal(err)
	}
	b := signedIn(t, server, "/bibliothek")
	b.focusSearch()
	b.eval(`document.querySelector("#filter details").open = true`)
	b.typeText("alpha")
	b.wait(foundNow + ` === "6 Alben"`)
	b.wait(`document.querySelector("#filter details").open`)
}
