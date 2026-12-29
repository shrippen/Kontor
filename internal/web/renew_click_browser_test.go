package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// stripSeen is longer than a strip takes to see that its run is over.
const stripSeen = 3500 * time.Millisecond

// listening is a server and a page on it with a track in the bar, so that
// clicks and forms swap pages.
func listening(t *testing.T) (*httptest.Server, func() *chromeTab) {
	t.Helper()
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	return server, func() *chromeTab {
		b := signedIn(t, server, "/album/Ann/%5B1994%5D%20Fog%20&%20Sea")
		const track = `document.querySelector("[data-play='0']")`
		b.wait(track + ` && !` + track + `.hidden`)
		b.eval(track + `.click()`)
		b.wait(`!document.getElementById("player").hidden && window.kontorShow`)
		return b
	}
}

// ending puts the strip of a run that is over into the page; its result is
// at link.
func (b *chromeTab) ending(link, more string) {
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", '<section id="run" data-scan="/stand?run" data-done="Fertig." data-lost="" data-of=""><div class="progress-bar"><i></i></div><span data-scan-text></span> <a href="` + link + `" data-scan-reload hidden>neu</a></section>` + more + `');
		for (const src of ["live", "focus", "replacepage", "kontor"]) {
			const s = document.createElement("script"); s.src = "/static/" + src + ".js"; s.async = false; document.body.append(s)
		}`)
}

func asking(method, address string) func(*http.Request) bool {
	return func(r *http.Request) bool { return r.Method == method && r.URL.RequestURI() == address }
}

const history1 = `document.querySelector('.nav-links a[href="/verlauf"]').click()`

// shownHistory is true once the clicked page shows and nothing is on its way.
const shownHistory = `location.pathname === "/verlauf" && !document.getElementById("view").hasAttribute("aria-busy")`

// The end of a run takes the reader back from no click: not while the page is
// under way, not once it shows, and not while the result is being fetched.
func TestRenewKeepsClickInBrowser(t *testing.T) {
	demand(t)
	for name, held := range map[string]string{"page under way": "/verlauf", "run asked about": "/stand?run", "result under way": "/wartung"} {
		t.Run(name, func(t *testing.T) {
			server, open := listening(t)
			asked, release := holdFirst(t, server, asking(http.MethodGet, held))
			b := open()
			b.ending("/wartung", "")
			if held == "/verlauf" {
				b.eval(history1)
				awaited(t, asked)
				time.Sleep(stripSeen)
			} else {
				awaited(t, asked)
				b.eval(history1)
				b.wait(shownHistory)
			}
			release()
			time.Sleep(time.Second)
			b.wait(shownHistory)
			b.noErrors()
		})
	}
}

// The answer to a form sent while a run ends stays on the page.
func TestRenewKeepsAnswerInBrowser(t *testing.T) {
	demand(t)
	server, open := listening(t)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/probe" { // a form answered by a page, here that of the health
			r.Method, r.URL.Path = http.MethodGet, "/gesundheit"
		}
		inner.ServeHTTP(w, r)
	})
	asked, release := holdFirst(t, server, asking(http.MethodPost, "/probe"))
	b := open()
	b.ending("/wartung", `<form method="post" action="/probe"><button id="go">go</button></form>`)
	b.eval(`document.getElementById("go").click()`)
	awaited(t, asked)
	time.Sleep(stripSeen)
	release()
	const answered = `document.title.includes("Gesundheit") && !document.getElementById("view").hasAttribute("aria-busy")`
	b.wait(answered)
	time.Sleep(time.Second)
	b.wait(answered)
	b.noErrors()
}

// Nor does the page of the downloads, which renews itself its own way.
func TestReloadKeepsClickInBrowser(t *testing.T) {
	demand(t)
	server, open := listening(t)
	asked, release := holdFirst(t, server, asking(http.MethodGet, "/verlauf"))
	b := open()
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", '<div data-live="old" data-of=""><a data-live-reload hidden></a></div>');
		for (const src of ["live", "nachschub"]) {
			const s = document.createElement("script"); s.src = "/static/" + src + ".js"; s.async = false; document.body.append(s)
		}`)
	b.eval(history1)
	awaited(t, asked)
	time.Sleep(stripSeen)
	release()
	time.Sleep(time.Second)
	b.wait(shownHistory)
	b.noErrors()
}

// The end of a run keeps the page and the filter the reader is at, not what a
// page says once; a link with a query of its own is followed.
func TestRenewKeepsAddressInBrowser(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	b := signedIn(t, server, "/wartung?seite=2&grund=x&haken=keine")
	for link, want := range map[string]string{"/wartung": "?seite=2", "/wartung?art=b": "?art=b"} {
		b.visit(server, "/wartung?seite=2&grund=x&haken=keine")
		b.wait(`window.kontorShow && document.readyState === "complete"`)
		b.ending(link, "")
		b.wait(`!document.getElementById("run")`)
		if got := b.eval(`location.search`); got != want {
			t.Errorf("%s: %v, want %s", link, got, want)
		}
	}
	b.noErrors()
}

// The focus on the sign and in a strip goes to what takes their place.
func TestRenewKeepsFocusInBrowser(t *testing.T) {
	demand(t)
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)
	b := signedIn(t, server, "/")
	b.wait(`window.kontorShow && document.readyState === "complete"`)
	const strip = `<div class="scan-strip"><a href="/wartung">w</a></div>`
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforebegin", '` + strip + `')`)

	for _, at := range []string{`[data-activity-sign]`, `.scan-strip a`} {
		b.eval(`(async () => {
			window.was = document.querySelector('` + at + `'); was.focus();
			const html = (await (await fetch(location.href)).text()).replace('<main id="view">', '` + strip + `<main id="view">');
			await window.kontorShow(html, new URL(location.href), () => () => {});
		})()`)
		b.wait(`!was.isConnected && document.activeElement === document.querySelector('` + at + `')`)
	}
	b.noErrors()
}

// Once a book is taken in, or moved, its page leads on by itself.
func TestArrivalGoneInBrowser(t *testing.T) {
	demand(t)
	for _, way := range []string{"einlagern", "verschieben"} {
		t.Run(way, func(t *testing.T) {
			a := newArrivals(t)
			a.withHistory(t)
			a.serve(t)
			postLocation(t, a.server, "/eingang/hoerbuch/vorschau", fogForm())
			found := a.idle(fogArrival)
			if found.Change == nil {
				t.Fatalf("no preview: %v", found.Failed)
			}
			gate := make(chan struct{})
			t.Cleanup(func() {
				select {
				case <-gate:
				default:
					close(gate)
				}
			})
			if err := a.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-gate; return nil }}); err != nil {
				t.Fatal(err)
			}
			b := signedIn(t, a.server, arrivalAt("", fogArrival))
			button := `document.querySelector("#ziel button[formaction$=einlagern]")`
			if way == "verschieben" {
				button = `document.querySelector("form[action$=verschieben] button")`
			}
			b.wait(button + ` && document.readyState === "complete"`)
			b.eval(button + `.click()`)
			if way == "verschieben" { // asked first
				const yes = `document.querySelector("form[action$=verschieben] input[name=confirm]")`
				b.wait(yes)
				b.eval(yes + `.form.querySelector("button").click()`)
			}
			b.wait(`location.pathname === "/eingang"`) // both lead to the inbox
			if got := b.eval(`sessionStorage.getItem("kontor-book-place")`); way == "einlagern" && got != nil {
				t.Errorf("place kept: %v", got)
			}
			b.visit(a.server, arrivalAt("", fogArrival)) // back on the page, it waits
			b.wait(`document.readyState === "complete" && location.pathname === "/eingang/hoerbuch"`)
			b.eval(`window.loadedOnce = true`)
			close(gate)
			b.wait(`location.pathname === "/eingang"`)
		})
	}
}

// Nor does the way to the inbox overtake a click the browser follows itself,
// with nothing playing.
func TestArrivalGoneKeepsClickInBrowser(t *testing.T) {
	demand(t)
	a := newArrivals(t)
	a.withHistory(t)
	a.serve(t)
	postLocation(t, a.server, "/eingang/hoerbuch/vorschau", fogForm())
	if found := a.idle(fogArrival); found.Change == nil {
		t.Fatalf("no preview: %v", found.Failed)
	}
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	if err := a.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-gate; return nil }}); err != nil {
		t.Fatal(err)
	}

	asked, release := holdFirst(t, a.server, asking(http.MethodGet, "/verlauf"))
	b := signedIn(t, a.server, arrivalAt("", fogArrival))
	const button = `document.querySelector("#ziel button[formaction$=einlagern]")`
	b.wait(button + ` && document.readyState === "complete"`)
	b.eval(button + `.click()`)
	b.wait(`location.pathname === "/eingang"`)
	b.visit(a.server, arrivalAt("", fogArrival)) // back on the page, it waits
	b.wait(`document.readyState === "complete" && location.pathname === "/eingang/hoerbuch"`)

	b.eval(history1)
	awaited(t, asked)
	open()
	time.Sleep(stripSeen) // the page asks and finds the book gone
	release()
	b.wait(`location.pathname !== "/eingang/hoerbuch" && document.readyState === "complete"`)
	if got := b.eval(`location.pathname`); got != "/verlauf" {
		t.Errorf("clicked /verlauf, shown: %v", got)
	}
}

// A book that failed to be taken in is shown where the reader left it.
func TestArrivalPlaceForgottenInBrowser(t *testing.T) {
	demand(t)
	a := newArrivals(t)
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Fatal(err)
	}
	a.books.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(a.db), Queue: a.queue, Joiner: program})
	a.serve(t)
	postLocation(t, a.server, "/eingang/hoerbuch/vorschau", fogForm())
	a.idle(fogArrival)

	b := signedIn(t, a.server, arrivalAt("", fogArrival))
	const store = `document.querySelector("#ziel button[formaction$=einlagern]")`
	b.wait(store + ` && document.readyState === "complete"`)
	b.eval(store + `.click()`)
	b.wait(`location.pathname === "/eingang"`)
	if got := b.eval(`sessionStorage.getItem("kontor-book-place")`); got != nil {
		t.Errorf("place kept: %v", got)
	}
}
