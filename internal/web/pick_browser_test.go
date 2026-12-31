package web_test

import (
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/repos"
)

const (
	coverButtons = `[...document.querySelectorAll(".cover-wall button.cover")]`
	coversOn     = coverButtons + `.filter((c) => c.getAttribute("aria-pressed") === "true").length`
	barSays      = `(document.querySelector(".bulk-bar .n")?.textContent ?? "")`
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
	b.wait(coversOn + ` === 1 && ` + barSays + `.startsWith("1 A")`)
	b.noErrors()
}

// Answers that overtake each other: shown is what is kept.
func TestPickOvertaken(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	inner := server.Config.Handler
	var picked, held atomic.Bool
	gate, waits := make(chan struct{}), make(chan struct{})
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPick(r) {
			picked.Store(true)
		}
		if isPick(r) || !picked.Load() || r.URL.Path != "/bibliothek" || !held.CompareAndSwap(false, true) {
			inner.ServeHTTP(w, r)
			return
		}
		// The wall after the first click, told after that of the second.
		late := httptest.NewRecorder()
		inner.ServeHTTP(late, r)
		close(waits)
		<-gate
		maps.Copy(w.Header(), late.Header())
		w.WriteHeader(late.Code)
		w.Write(late.Body.Bytes())
	})
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	awaited(t, waits)
	b.eval(coverButtons + `[1].click()`)
	keptCount(t, d, 2)
	time.Sleep(settle)
	close(gate)
	time.Sleep(settle)
	b.wait(coversOn + ` === 2 && ` + barSays + `.startsWith("2 A")`)
	b.noErrors()
}

// holdWall keeps back, or fails, the wall as it is asked for anew after two
// picks: the third time a script gets it, counted from arm on. It is set before a
// browser comes, as the server may not get another handler while it answers.
func holdWall(server *httptest.Server, fails bool) (arm func(), asked chan struct{}, release func()) {
	inner := server.Config.Handler
	var armed atomic.Bool
	var got atomic.Int32
	asked, gate := make(chan struct{}), make(chan struct{})
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !armed.Load() || r.URL.Path != "/bibliothek" || r.Header.Get("Sec-Fetch-Dest") != "empty" || got.Add(1) != 3 {
			inner.ServeHTTP(w, r)
			return
		}
		if fails {
			close(asked)
			http.Error(w, "gone", http.StatusInternalServerError)
			return
		}
		late := httptest.NewRecorder()
		inner.ServeHTTP(late, r)
		close(asked)
		<-gate
		maps.Copy(w.Header(), late.Header())
		w.WriteHeader(late.Code)
		w.Write(late.Body.Bytes())
	})
	return func() { armed.Store(true) }, asked, sync.OnceFunc(func() { close(gate) })
}

// Two clicks at once, and the wall asked for after them comes late or not at
// all: what is kept shows as kept.
func TestPickLateWall(t *testing.T) {
	demand(t)
	for _, fails := range []bool{false, true} {
		server, d := wallSite(t, 12)
		arm, asked, release := holdWall(server, fails)
		b := signedIn(t, server, "/bibliothek?auswahl=1")
		b.focusSearch()
		t.Cleanup(release)
		arm()
		b.eval(coverButtons + `.slice(0, 2).forEach((c) => c.click())`)
		awaited(t, asked)
		if fails {
			b.wait(`!document.querySelector("[data-live-lost]").hidden && ` + coversOn + ` === 2`)
			keptCount(t, d, 2)
			continue
		}
		b.eval(coverButtons + `[2].click()`)
		b.wait(barSays + `.startsWith("3 A")`)
		release()
		time.Sleep(settle)
		keptCount(t, d, 3)
		b.wait(coversOn + ` === 3 && ` + barSays + `.startsWith("3 A")`)
		b.noErrors()
	}
}

// What is typed before the last of the picked is gone stays the search.
func TestPickLeavesWithText(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 12)
	postLocation(t, server, "/auswahl?auswahl=1", url.Values{"wie": {"dazu"}, "album": {"A/001"}})
	asked, release := holdFirst(t, server, isPick)
	b := signedIn(t, server, "/bibliothek?nur=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	awaited(t, asked)
	b.focusSearch()
	b.typeText("alpha")
	release()
	b.wait(foundNow + ` === "6 Alben" && !location.search.includes("nur=") && document.querySelector("form[data-typing] input[type=search]").value === "alpha"`)
	b.noErrors()
}

// On and off again at once: the second is sent once the first is answered.
func TestPickOnAndOff(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	asked, release := holdFirst(t, server, isPick)
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(coverButtons + `[0].click()`)
	awaited(t, asked)
	b.eval(coverButtons + `[0].click()`)
	time.Sleep(settle)
	release()
	b.wait(`document.querySelector(".bulk-bar") === null || ` + barSays + `.startsWith("0")`)
	time.Sleep(settle)
	keptCount(t, d, 0)
	b.wait(coversOn + ` === 0`)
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
