package web_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// settle is how long a late answer has to do its harm.
const settle = 500 * time.Millisecond

// holdSearch keeps the answers of the search back until release is called, but
// that for the text free.
func holdSearch(t *testing.T, server *httptest.Server, free string) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/suche" && r.URL.Query().Get("q") != free {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
		}
		inner.ServeHTTP(w, r)
	})
	return release
}

// german has the browser ask for the German pages, whatever the machine speaks.
func (b *chromeTab) german() {
	b.call("Network.enable", nil)
	b.call("Network.setExtraHTTPHeaders", map[string]any{"headers": map[string]any{"Accept-Language": "de"}})
}

// quickTab shows the history with a signed-in browser.
func quickTab(t *testing.T, server *httptest.Server) *chromeTab {
	t.Helper()
	b := openChrome(t)
	b.german()
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})
	b.call("Page.navigate", map[string]any{"url": server.URL + "/verlauf"})
	b.wait(`document.querySelector("[data-quick]") && document.readyState === "complete"`)
	return b
}

const quickOpen = `document.getElementById("quick").open`

// An answer that comes after the box was closed fills no field opened anew.
func TestQuickLateAnswer(t *testing.T) {
	demand(t)
	server := quickSite(t)
	release := holdSearch(t, server, "")
	b := quickTab(t, server)

	b.key("k", 'K', true)
	b.wait(quickOpen)
	b.call("Input.insertText", map[string]any{"text": "fog"})
	b.key("Escape", 27, false)
	b.wait(`!` + quickOpen)
	b.key("k", 'K', true)
	b.wait(quickOpen)
	release()
	time.Sleep(settle)
	if got := b.eval(`document.querySelectorAll("#quick-list [role=option]").length`); got != 0.0 {
		t.Errorf("%v old hits in the empty field", got)
	}
}

// Enter and then Esc before the answer goes nowhere.
func TestQuickLeftBeforeAnswer(t *testing.T) {
	demand(t)
	server := quickSite(t)
	release := holdSearch(t, server, "")
	b := quickTab(t, server)

	b.key("k", 'K', true)
	b.wait(quickOpen)
	b.call("Input.insertText", map[string]any{"text": "bibliothek"})
	b.eval(`window.stayed = true`)
	b.key("Enter", 13, false)
	b.key("Escape", 27, false)
	b.wait(`!` + quickOpen)
	release()
	time.Sleep(settle)
	if b.eval(`location.pathname === "/verlauf" && window.stayed === true`) != true {
		t.Errorf("went to %v", b.eval("location.pathname"))
	}
}

// A click on the button with a key held is the browser's: a new tab or window.
func TestQuickModifiedClick(t *testing.T) {
	demand(t)
	b := quickTab(t, quickSite(t))

	for _, held := range []string{"ctrlKey", "metaKey", "shiftKey"} {
		got := b.eval(`(() => { let taken
			addEventListener("click", (event) => { taken = event.defaultPrevented; event.preventDefault() }, { once: true })
			document.querySelector("[data-quick]").dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ` + held + `: true }))
			return taken || ` + quickOpen + ` })()`)
		if got != false {
			t.Errorf("%s: the click is taken", held)
		}
	}
}

// Enter and then more typing before the answer opens nothing: neither the hit
// still listed nor, later, one of the new text.
func TestQuickTypedOn(t *testing.T) {
	demand(t)
	server := quickSite(t)
	holdSearch(t, server, "bibliothek")
	b := quickTab(t, server)

	b.key("k", 'K', true)
	b.wait(quickOpen)
	b.call("Input.insertText", map[string]any{"text": "bibliothek"})
	b.wait(`document.querySelector("#quick-list [role=option]")`)
	b.call("Input.insertText", map[string]any{"text": "x"})
	b.key("Enter", 13, false)
	b.call("Input.insertText", map[string]any{"text": "y"})
	time.Sleep(settle)
	if got := b.eval("location.pathname"); got != "/verlauf" {
		t.Errorf("went to %v", got)
	}
}

// The box closed and opened at once still searches: "close" comes late.
func TestQuickReopened(t *testing.T) {
	demand(t)
	b := quickTab(t, quickSite(t))

	b.key("k", 'K', true)
	b.wait(quickOpen)
	b.eval(`(() => { document.getElementById("quick").close()
		document.querySelector("[data-quick]").click()
		const field = document.getElementById("quick-q")
		field.value = "fog"
		field.dispatchEvent(new Event("input", { bubbles: true })) })()`)
	b.wait(`document.querySelector("#quick-list [role=option]")`)
}

// Signed out, the box says so and leads to the sign-in.
func TestQuickBoxSignedOut(t *testing.T) {
	demand(t)
	b := quickTab(t, quickSite(t))

	b.key("k", 'K', true)
	b.wait(quickOpen)
	b.call("Network.clearBrowserCookies", nil)
	b.call("Input.insertText", map[string]any{"text": "fog"})
	b.wait(`document.querySelector("#quick a[href='/anmelden']")?.closest("[data-quick-out]").hidden === false`)
	b.wait(`!document.getElementById("quick-said").textContent`)
}
