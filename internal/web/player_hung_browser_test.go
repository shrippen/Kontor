package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// hangOn keeps the requests the server has for which hung is true unanswered.
func hangOn(t *testing.T, server *httptest.Server, hung func(*http.Request) bool) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hung(r) {
			inner.ServeHTTP(w, r)
			return
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
}

// noteWait cuts the limit of an asking short and notes it, so that a test does
// not wait for it.
const noteWait = `window.limits = []; const real = AbortSignal.timeout.bind(AbortSignal); AbortSignal.timeout = (ms) => { window.limits.push(ms); return real(500); }`

func (b *chromeTab) limited(ms int) {
	b.t.Helper()
	if b.eval(fmt.Sprintf(`window.limits.includes(%d)`, ms)) != true {
		b.t.Errorf("given up after %v ms, not %d", b.eval(`window.limits`), ms)
	}
}

// unlisted is what is said of a list that did not arrive.
const unlisted = `document.querySelector("[data-note]").textContent === "Die Liste kam nicht. Versuch es noch einmal."`

const listPath = "/ton/hoerbuch/kapitel"

// listLimit is how long a list may take (player.js), in ms.
const listLimit = 120_000

// A list nobody sends is given up: the button is free again and it is said.
func TestListHungInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	hangOn(t, server, func(r *http.Request) bool { return r.URL.Path == listPath })
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.wait(`document.querySelector("[data-load]")?.hidden === false && window.kontorLive`)
	b.eval(noteWait)

	b.press("[data-load]")
	b.wait(`document.querySelector("[data-load]").disabled`)
	b.wait(`!document.querySelector("[data-load]").disabled`)
	b.wait(unlisted)
	b.limited(listLimit)
	b.noErrors()
}

// A line that breaks says the same.
func TestListBrokenInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == listPath {
			panic(http.ErrAbortHandler)
		}
		inner.ServeHTTP(w, r)
	})
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.wait(`document.querySelector("[data-load]")?.hidden === false && window.kontorLive`)

	b.press("[data-load]")
	b.wait(unlisted)
	b.wait(`!document.querySelector("[data-load]").disabled`)
	b.noErrors()
}

// The question why a track does not play is given up too.
func TestWhyHungInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	hangOn(t, server, func(r *http.Request) bool { return r.Method == http.MethodHead })
	b := openChrome(t)
	b.german()
	b.call("Page.enable", nil)
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": noCodec})
	b.visit(server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.press("[data-load]")
	b.wait(`document.querySelector("[data-sounds] [data-queue]")`)
	b.eval(noteWait)

	b.press("[data-sounds] [data-queue]")
	b.wait(`document.querySelector("#player [data-status]").textContent === document.querySelector("#player").dataset.failed`)
	b.limited(answerLimit)
}

// Firefox calls the limit that strikes after the headers "AbortError".
func TestListCutShortInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.wait(`document.querySelector("[data-load]")?.hidden === false && window.kontorLive`)
	b.eval(`Response.prototype.text = () => Promise.reject(new DOMException("", "AbortError"))`)

	b.press("[data-load]")
	b.wait(unlisted)
	b.noErrors()
}
