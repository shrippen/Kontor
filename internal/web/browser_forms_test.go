package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// stubs answers in place of the server where a test says so, by method and
// path. A stub that returns false leaves the request to the server.
type stubs struct {
	mu   sync.Mutex
	of   map[string]func(http.ResponseWriter, *http.Request) bool
	seen map[string]int
}

func (s *stubs) set(what string, answer func(http.ResponseWriter, *http.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.of[what] = answer
}

func (s *stubs) count(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[what]
}

func stubbed(server *httptest.Server) *stubs {
	out := &stubs{of: map[string]func(http.ResponseWriter, *http.Request) bool{}, seen: map[string]int{}}
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		what := r.Method + " " + r.URL.Path
		out.mu.Lock()
		out.seen[what]++
		answer := out.of[what]
		out.mu.Unlock()
		if answer != nil && answer(w, r) {
			return
		}
		inner.ServeHTTP(w, r)
	})
	return out
}

// moved answers a form as swap.go does a redirect.
func moved(to string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("X-Kontor-Moved", to)
		return true
	}
}

// playing opens a signed in tab that plays the tracks of an album.
func playing(t *testing.T) (*chromeTab, *stubs) {
	t.Helper()
	demand(t)
	server, _, _ := soundSite(t)
	answers := stubbed(server)
	b := openChrome(t)
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})
	b.call("Page.navigate", map[string]any{"url": server.URL + "/album/Cy/Tones%20&%20more"})
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`document.querySelector("[data-queue]").click()`)
	b.plays()
	return b, answers
}

// goesTo follows a link of the menu and waits for its page.
func (b *chromeTab) goesTo(path string) {
	b.t.Helper()
	b.eval(`window.loadedOnce = true; document.querySelector("nav a[href='` + path + `']").click()`)
	b.wait(`location.pathname === "` + path + `" && !document.getElementById("view").hasAttribute("aria-busy")`)
}

// post puts a form that posts to action into the page and sends it.
func (b *chromeTab) post(id, action string) {
	b.t.Helper()
	b.eval(`document.querySelector("main").insertAdjacentHTML("beforeend", '<form id="` + id + `" method="post" action="` + action + `"></form>')`)
	b.send(id)
}

func (b *chromeTab) send(id string) {
	b.t.Helper()
	b.eval(`document.getElementById("` + id + `").requestSubmit()`)
}

// An answer that cannot be swapped in is loaded, also when it differs from
// the page shown only in "#…".
func TestBrowserLoadsAnchor(t *testing.T) {
	b, answers := playing(t)
	b.goesTo("/wartung")
	answers.set("POST /test/send", moved("/wartung#below"))
	answers.set("GET /wartung", func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("X-Kontor-Swap") == "" {
			return false
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<p>another build</p>")
		return true
	})

	b.post("send", "/test/send")
	b.wait(`!window.loadedOnce && location.hash === "#below" && document.querySelector("main") && !document.getElementById("view").hasAttribute("aria-busy")`)
}

// A form under way locks itself alone: a double click sends it once, the
// forms of other pages go. Its answer, come after another page was asked for,
// is dropped.
func TestBrowserLocksOneForm(t *testing.T) {
	b, answers := playing(t)
	b.goesTo("/wartung")
	release := make(chan struct{})
	t.Cleanup(sync.OnceFunc(func() { close(release) }))
	answered := make(chan struct{})
	answers.set("POST /test/slow", func(w http.ResponseWriter, r *http.Request) bool {
		<-release
		defer close(answered)
		return moved("/wartung")(w, r)
	})
	answers.set("POST /test/quick", moved("/verlauf"))

	b.post("slow", "/test/slow")
	b.send("slow")
	b.goesTo("/bibliothek")
	b.post("quick", "/test/quick")
	b.wait(`location.pathname === "/verlauf"`)
	if got := answers.count("POST /test/slow"); got != 1 {
		t.Errorf("the slow form was sent %d times", got)
	}

	release <- struct{}{}
	<-answered
	time.Sleep(time.Second) // time for a wrong swap
	if got := b.eval(`location.pathname`); got != "/verlauf" {
		t.Errorf("the late answer led to %v", got)
	}
}

// Signing out forgets what played, also when the page wrote the address of
// the form in full.
func TestBrowserForgetsAtSignout(t *testing.T) {
	b, _ := playing(t)
	b.wait(`sessionStorage.getItem("kontor-player")`)
	b.eval(`const f = document.querySelector("form[action='/abmelden']"); f.setAttribute("action", new URL("/abmelden", location.href).href);
		f.addEventListener("submit", (e) => e.preventDefault()); f.requestSubmit()`)
	if got := b.eval(`sessionStorage.getItem("kontor-player")`); got != nil {
		t.Error("still stored:", got)
	}
}

// Closed, the button of the track offers to play it again.
func TestBrowserRowAfterClose(t *testing.T) {
	b, _ := playing(t)
	name := `document.querySelector("[data-play='0']").getAttribute("aria-label")`
	b.wait(name + `.startsWith("Pause")`)
	b.eval(`document.querySelector("#player [data-do=close]").click()`)
	if got := b.eval(name + ` === document.getElementById("player").dataset.playOf.replace("%s", "Plain")`); got != true {
		t.Error("the button is still named", b.eval(name))
	}
}

// P pauses also while the slider of the bar has the focus.
func TestBrowserKeyOnSlider(t *testing.T) {
	b, _ := playing(t)
	b.eval(`const r = document.querySelector("#player input"); r.focus(); r.dispatchEvent(new KeyboardEvent("keydown", {key: "p", bubbles: true}))`)
	if got := b.eval(`document.querySelector("#player [data-icon=pause]").hidden`); got != true {
		t.Error("still playing")
	}
}

// On a phone the button beside the title opens the filters of the music, and
// they stay open while the search is typed.
func TestPhoneFilter(t *testing.T) {
	demand(t)
	server, _, _ := soundSite(t)
	b := openChrome(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})
	b.call("Page.navigate", map[string]any{"url": server.URL + "/bibliothek"})

	const shown = `document.getElementById("filter").offsetHeight > 0`
	b.wait(`document.readyState === "complete" && document.querySelector(".cover-wall") && !(` + shown + `)`)
	b.eval(`document.querySelector(".filter-toggle").click()`)
	b.wait(shown)

	b.eval(`const q = document.querySelector("main [name=q]"); q.value = "zzz"; q.dispatchEvent(new Event("input", {bubbles: true}))`)
	b.wait(`!document.querySelector(".cover-wall") && document.querySelector(".filter-toggle").getAttribute("aria-expanded") === "true" && ` + shown)
}
