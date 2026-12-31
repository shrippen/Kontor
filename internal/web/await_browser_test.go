package web_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/discover"
)

const (
	// pollGap is longer than the wait between two askings.
	pollGap = 3 * time.Second
	// scriptDelay holds back the scripts of a page.
	scriptDelay = time.Second
)

// gatedSource answers once the gate opens.
type gatedSource struct {
	nobody
	gate chan struct{}
}

func (g gatedSource) Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error) {
	select {
	case <-g.gate:
	case <-ctx.Done():
	}
	return g.nobody.Similar(ctx, artist)
}

// searching serves the discoveries while their search runs, with something put
// aside to unfold.
func searching(t *testing.T) (*httptest.Server, chan struct{}) {
	t.Helper()
	gate := make(chan struct{})
	server, d := discoverWorld(t, annID, discover.Named{Name: model.ServiceDeezer, Source: gatedSource{gate: gate}})
	if err := repos.NewDiscover(d).Hide(model.Hidden{Kind: model.HiddenArtist, ID: boID, Name: "Cy"}); err != nil {
		t.Fatal(err)
	}
	sent(t, server, "/entdecken/suchen", nil)
	return server, gate
}

const (
	waitShown  = `document.querySelector("#view [data-await]")`
	foldButton = `document.querySelector("#view details button")`
)

// The result comes without a load; an open fold stays open, the focus on its
// button, and then nothing more is asked.
func TestAwaitRenewsInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	asked := counted(server)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	b.eval(`window.loadedOnce = true; document.querySelector("#view details summary").click()`)
	b.wait(`(` + foldButton + `.focus(), document.activeElement === ` + foldButton + `)`)

	close(gate)
	b.wait(`!` + waitShown)
	b.wait(`document.querySelector("[data-renewed]").textContent.startsWith("Der Auftrag ist fertig")`)
	b.wait(`window.loadedOnce && document.querySelector("#view details").open && document.activeElement === ` + foldButton)

	before := asked.of("GET /entdecken")
	b.eval(look)
	time.Sleep(pollGap)
	if after := asked.of("GET /entdecken"); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}
	b.noErrors()
}

// What was typed stays: a button offers the result, and nothing more is asked.
func TestAwaitKeepsTypedInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	asked := counted(server)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorLive`)
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", "<input id=typed>"); document.getElementById("typed").value = "half a wo"`)
	b.eval(`history.replaceState(null, "", "?q=half")`) // as a search does while typed in

	close(gate)
	b.wait(`!document.querySelector("[data-await-stale]").hidden`)
	b.wait(`document.getElementById("typed").value === "half a wo" && ` + waitShown + `.hidden`)

	before := asked.of("GET /entdecken")
	b.eval(look)
	time.Sleep(pollGap)
	if after := asked.of("GET /entdecken"); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}

	b.wait(`document.querySelector("[data-await-stale] a").search === "?q=half"`)
	b.eval(`document.querySelector("[data-await-stale] a").click()`)
	b.wait(`!document.getElementById("typed") && !` + waitShown)
	b.noErrors()
}

// The result takes away nothing in use outside the page: the open search with
// its text, the focus in the head, an open menu. The numbers of the menu are new.
func TestAwaitLeavesSearchInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	b.eval(`document.querySelector("[data-quick]").click()`)
	b.wait(`document.getElementById("quick").open`)
	b.eval(`document.getElementById("quick-q").value = "half a wo"; document.querySelector(".bottom-nav details").open = true`)

	close(gate)
	b.wait(`!` + waitShown)
	b.wait(`document.getElementById("quick").open && document.getElementById("quick-q").value === "half a wo" && document.activeElement.id === "quick-q"`)
	b.wait(`document.querySelector(".bottom-nav details").open`)
	b.noErrors()
}

func TestAwaitLeavesMenuFocusInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	b.eval(`window.link = document.querySelector('.nav-links a[href="/verlauf"]'); link.focus();
		document.querySelector('.nav-links a[href="/wartung"] span').textContent = "old"`)

	close(gate)
	b.wait(`!` + waitShown)
	b.wait(`document.activeElement === link && link.isConnected`)
	b.wait(`document.querySelector('.nav-links a[href="/wartung"] span').textContent !== "old"`)
	b.noErrors()
}

// The focus is set with the new page, not after its scripts: what is chosen
// meanwhile stays chosen.
func TestAwaitFocusAtOnceInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	var slow atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() && strings.HasSuffix(r.URL.Path, ".js") {
			time.Sleep(scriptDelay)
		}
		inner.ServeHTTP(w, r)
	})
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	b.call("Network.enable", nil)
	b.call("Network.setCacheDisabled", map[string]any{"cacheDisabled": true})
	b.eval(`document.querySelector("#view details summary").click()`)
	b.wait(`(` + foldButton + `.focus(), document.activeElement === ` + foldButton + `)`)

	slow.Store(true)
	close(gate)
	b.wait(`!` + waitShown)
	b.eval(`document.querySelector("#view .btn-accent").focus()`)
	time.Sleep(2 * scriptDelay)
	b.wait(`document.activeElement === document.querySelector("#view .btn-accent")`)
}

// The word of a finished job goes with the page it was said on.
func TestAwaitWordGoesInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	b := signedIn(t, server, "/entdecken")
	b.wait(waitShown + ` && window.kontorShow`)
	close(gate)
	b.wait(`document.querySelector("[data-renewed]").textContent`)

	// With the player shown, links swap the page.
	b.eval(`document.getElementById("player").hidden = false; document.querySelector('.nav-links a[href="/wartung"]').click()`)
	b.wait(`location.pathname === "/wartung"`)
	b.wait(`!document.querySelector("[data-renewed]").textContent`)
}

// With something typed, the other waits are still asked for.
func TestAwaitAsksOnInBrowser(t *testing.T) {
	demand(t)
	server, gate := searching(t)
	var second atomic.Bool
	second.Store(true)
	alsoWaits(server, "/entdecken", &second)
	asked := counted(server)
	b := signedIn(t, server, "/entdecken")
	b.wait(`document.querySelector('[data-await="second"]') && window.kontorLive`)
	b.eval(`document.getElementById("view").insertAdjacentHTML("beforeend", "<input id=typed>"); document.getElementById("typed").value = "x"`)

	close(gate)
	b.wait(`!document.querySelector("[data-await-stale]").hidden`)
	second.Store(false)
	b.eval(look)
	b.wait(`document.querySelector('[data-await="second"]').hidden`)

	before := asked.of("GET /entdecken")
	b.eval(look)
	time.Sleep(pollGap)
	if after := asked.of("GET /entdecken"); after != before {
		t.Errorf("still asked: %d, then %d", before, after)
	}
}

// alsoWaits adds a second wait to the page at path while on is set.
func alsoWaits(server *httptest.Server, path string, on *atomic.Bool) {
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != path || !on.Load() {
			inner.ServeHTTP(w, r)
			return
		}
		r.Header.Del("Accept-Encoding")
		page := httptest.NewRecorder()
		inner.ServeHTTP(page, r)
		maps.Copy(w.Header(), page.Header())
		w.Header().Del("Content-Length")
		w.WriteHeader(page.Code)
		_, _ = w.Write([]byte(strings.Replace(page.Body.String(), "</main>", `<p data-await="second">more</p></main>`, 1)))
	})
}

// Chromium gives up the crossfade of a page that comes too late and reports it
// as unhandled: no fault of the page. Nothing else is left out.
func TestFaultsLeaveOutTransition(t *testing.T) {
	told := func(description string) string {
		return `{"exceptionDetails":{"text":"Uncaught (in promise)","exception":{"description":"` + description + `"}}}`
	}
	aborted := told("InvalidStateError: Transition was aborted because of invalid state. Page already revealed")
	others := []string{told("InvalidStateError: The object is in an invalid state."), told("TypeError: no"), "Content Security Policy"}
	if got := faults(append([]string{aborted}, others...)); !slices.Equal(got, others) {
		t.Errorf("faults: %q", got)
	}
}
