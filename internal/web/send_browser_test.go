package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// What scripts send goes through static/live.js: with a limit, and it knows a
// sign-out.

// cutLimit shortens the limit of what a script asks, so that the test does not
// wait for it.
const cutLimit = `const real = AbortSignal.timeout.bind(AbortSignal); AbortSignal.timeout = () => real(500)`

// unanswered has the server leave every POST of path open.
func unanswered(t *testing.T, server *httptest.Server, path string) {
	t.Helper()
	release := make(chan struct{})
	stop := sync.OnceFunc(func() { close(release) })
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == path {
			<-release
			return
		}
		inner.ServeHTTP(w, r)
	})
	t.Cleanup(stop)
}

// Signed out, the builder says so, not that Kontor cannot be reached.
func TestBuilderSignedOutInBrowser(t *testing.T) {
	demand(t)
	b := newBuilderSite(t).open(t, builderRules)
	b.call("Network.clearBrowserCookies", nil)
	b.retype("ch-0-albumtypes", "2")
	b.wait(`document.querySelector("[data-lost-said]")`)
	if got, _ := b.eval(`document.querySelector("[data-lost-said] p").textContent`).(string); !strings.Contains(got, "in einem anderen Tab") || !strings.Contains(got, "verfällt sie") {
		t.Errorf("the builder says %q", got)
	}
}

// A form of a row nobody answers is given up and said; it is not sent again.
func TestInboxRowUnanswered(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	unanswered(t, server, previewPath)
	requests := counted(server)
	b := signedIn(t, server, "/eingang")

	b.wait(liveRow)
	b.eval(cutLimit)
	heldAsking(b, liveRow, "[data-preview]")

	b.wait(sorryText + `.includes("` + sorryUnsure + `")`)
	sentOnce(t, requests, previewPath)
}

// A pick nobody answers is given up: the page says that Kontor does not answer.
func TestPickUnanswered(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 12)
	unanswered(t, server, "/auswahl")
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(cutLimit)
	b.eval(coverButtons + `[0].click()`)
	b.wait(`!document.querySelector("[data-live-lost]").hidden && ` + coversOn + ` === 0`)
}
