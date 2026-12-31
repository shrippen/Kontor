package web_test

import (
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
const noteWait = `const real = AbortSignal.timeout.bind(AbortSignal); AbortSignal.timeout = (ms) => { window.limit = ms; return real(500); }`

func (b *chromeTab) limited() {
	b.t.Helper()
	if got := b.eval(`window.limit`); got != float64(answerLimit) {
		b.t.Errorf("given up after %v ms", got)
	}
}

// A list nobody sends is given up: the button is free again and it is said.
func TestListHungInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	hangOn(t, server, func(r *http.Request) bool { return r.URL.Path == "/ton/hoerbuch/kapitel" })
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.wait(`document.querySelector("[data-load]")?.hidden === false && window.kontorLive`)
	b.eval(noteWait)

	b.press("[data-load]")
	b.wait(`document.querySelector("[data-load]").disabled`)
	b.wait(`!document.querySelector("[data-load]").disabled`)
	b.wait(`document.querySelector("[data-note]").textContent === document.querySelector("#player").dataset.failed`)
	b.limited()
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
	b.limited()
}
