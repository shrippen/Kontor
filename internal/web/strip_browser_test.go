package web_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	// signAsks is longer than the sign waits between askings while at work.
	signAsks    = 6 * time.Second
	stripBox    = `document.querySelector(".scan-strip[data-scan]")`
	stripText   = stripBox + `.querySelector("[data-scan-text]").textContent`
	stripReload = stripBox + `.querySelector("[data-scan-reload]")`
	// stripEnded is true once the strip says that the run is over.
	stripEnded = stripText + ` === ` + stripBox + `.dataset.done`
)

// stripSite serves the start page while a scan runs until end is called;
// meanwhile says what becomes of an asking about it.
func stripSite(t *testing.T, meanwhile func(w http.ResponseWriter, r *http.Request) (answered bool)) (b *chromeTab, server *httptest.Server, end func()) {
	t.Helper()
	d, _, lib := oneAlbum(t)
	end = busyScan(t, lib)
	server = serve(t, d, lib)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stand" && meanwhile(w, r) {
			return
		}
		inner.ServeHTTP(w, r)
	})
	b = signedIn(t, server, "/")
	b.wait(stripBox + ` && document.readyState === "complete"`)
	return b, server, end
}

// Askings that fail are told, and the strip goes on to the end of the run.
func TestScanStripRecovers(t *testing.T) {
	demand(t)
	var down atomic.Bool
	down.Store(true)
	b, _, end := stripSite(t, func(w http.ResponseWriter, _ *http.Request) bool {
		if !down.Load() {
			return false
		}
		w.WriteHeader(http.StatusBadGateway)
		return true
	})

	b.wait(stripText + ` === ` + stripBox + `.dataset.lost && !` + stripReload + `.hidden`)
	down.Store(false)
	b.wait(stripText + ` !== ` + stripBox + `.dataset.lost && ` + stripReload + `.hidden`)
	end()
	b.wait(stripEnded)
	b.noErrors()
}

// An asking nobody answers is given up, and the next one is made.
func TestScanStripHungRequest(t *testing.T) {
	demand(t)
	var hang atomic.Bool
	hang.Store(true)
	release := make(chan struct{})
	b, _, end := stripSite(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if !hang.CompareAndSwap(true, false) {
			return false
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
		return true
	})
	t.Cleanup(func() { close(release) })

	// The limit is noted and cut short, so that the test does not wait for it.
	b.eval(`const real = AbortSignal.timeout.bind(AbortSignal); AbortSignal.timeout = (ms) => { window.limit = ms; return real(500); }`)
	until(t, func() bool { return !hang.Load() })
	end()
	b.wait(stripEnded)
	if got := b.eval(`window.limit`); got != float64(answerLimit) {
		t.Errorf("given up after %v ms", got)
	}
	b.noErrors()
}

// Signed out, the strip says so and asks no more.
func TestScanStripSignedOut(t *testing.T) {
	demand(t)
	var asked atomic.Int32
	b, _, _ := stripSite(t, func(http.ResponseWriter, *http.Request) bool {
		asked.Add(1)
		return false
	})

	b.call("Network.clearBrowserCookies", nil)
	b.wait(stripText + ` === ` + stripBox + `.dataset.out && !` + stripReload + `.hidden`)
	time.Sleep(signAsks) // once more, as the strip ended
	before := asked.Load()
	time.Sleep(signAsks)
	if after := asked.Load(); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}
	b.noErrors()
}

// A run whose address is no more, e.g. of a library taken out of kontor.yaml,
// is asked for no longer, and the sign asks by itself again.
func TestScanStripGone(t *testing.T) {
	demand(t)
	var asked atomic.Int32
	b, _, end := stripSite(t, func(w http.ResponseWriter, _ *http.Request) bool {
		if asked.Add(1) > 1 {
			return false
		}
		w.WriteHeader(http.StatusNotFound)
		return true
	})

	b.wait(stripText + ` === ` + stripBox + `.dataset.lost && !` + stripReload + `.hidden`)
	end()
	b.wait(`document.querySelector("[data-activity-sign] .pill").dataset.state === "off"`)
	if text := b.eval(stripText + ` === ` + stripBox + `.dataset.lost`); text != true {
		t.Error("the strip went on asking")
	}
	b.noErrors()
}

// The search while typing asks by live.js, so that has to come first.
func TestTypingAfterLive(t *testing.T) {
	_, body := get(t, site(t), "/bibliothek", "de")
	live, typing := strings.Index(body, "/static/live.js"), strings.Index(body, "/static/typing.js")
	if live < 0 || typing < live {
		t.Errorf("live.js at %d, typing.js at %d", live, typing)
	}
}

// The search from anywhere and the player ask by live.js too, and take input as
// soon as they run: it has to run before them.
func TestLiveLoadsFirst(t *testing.T) {
	d, _, lib := oneAlbum(t)
	server := serve(t, d, lib)

	_, body := get(t, server, "/", "de")
	live := regexp.MustCompile(`<script src="/static/live\.js[^"]*" defer>`).FindStringIndex(body)
	for _, later := range []string{"/static/player.js", "/static/quick.js"} {
		if at := strings.Index(body, later); live == nil || at < live[0] {
			t.Errorf("live.js at %v, %s at %d", live, later, at)
		}
	}
}
