package web_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	standAsk = "GET /eingang/stand"
	pageAsk  = "GET /eingang"
	lostNote = `document.querySelector("#view [data-live-lost]")`
	outNote  = `document.querySelector("#view [data-live-out]")`
	// look has the page ask at once, as a return to the tab does.
	look    = `document.dispatchEvent(new Event("visibilitychange"))`
	hideTab = `window.hid = true; Object.defineProperty(document, "hidden", { get: () => window.hid, configurable: true })`
	// shownIn is long enough for an answer to be shown.
	shownIn = 500 * time.Millisecond
)

// ready waits until the scripts of the inbox run.
func (b *chromeTab) ready() {
	b.t.Helper()
	b.wait(`document.readyState === "complete" && window.kontorInPlace`)
}

// bareInbox serves a folder of the music with all a row can offer, whose
// preview as ferryRelease adds buttons above some of them.
func bareInbox(t *testing.T) (*httptest.Server, *inbox.Service) {
	t.Helper()
	return bareTagged(t, nil)
}

// bareTagged is bareInbox with further tags on each file.
func bareTagged(t *testing.T, more model.Tags) (*httptest.Server, *inbox.Service) {
	t.Helper()
	data, err := os.ReadFile("../wrkit/testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release/"+ferryRelease {
			w.Write(data)
			return
		}
		w.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	d, folders := testkit.Database(t), testkit.Folders(t)
	for i, title := range []string{"Harbour", "Open Sea"} {
		tags := model.Tags{"TITLE": {title}, "TRACKNUMBER": {strconv.Itoa(i + 1)}}
		maps.Copy(tags, more)
		testkit.Audio(t, folders[model.RootInbox]+"/preview/Bare/"+title+".flac", tags)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, nil, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	return server, in
}

// The focus stays on the same button though others come above it, and leaves
// a button that would now store another preview.
func TestInboxLiveFocus(t *testing.T) {
	demand(t)
	server, in := bareInbox(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")

	const (
		row    = `document.querySelector('[data-row="preview/Bare"]')`
		entry  = row + `.querySelector('form[action="/eingang/eintragen"] button')`
		store  = row + `.querySelector('form[action="/eingang/einlagern"] button')`
		number = row + `.querySelector('input[name=change]')?.value`
	)
	preview := url.Values{"folder": {"preview/Bare"}, "other": {ferryRelease}}

	b.wait(row)
	b.eval(row + `.querySelector("details.actions").open = true; ` + entry + `.focus()`)
	post(t, server, "/eingang/vorschau", preview, "same-origin")
	b.wait(store)
	b.wait(`document.activeElement === ` + entry)

	b.eval(`window.first = ` + number + `; ` + store + `.focus()`)
	post(t, server, "/eingang/vorschau", preview, "same-origin")
	b.wait(number + ` && ` + number + ` !== window.first`)
	b.wait(`document.activeElement === ` + row)
	b.noErrors()
}

// broken has the server answer the path with status while it is not 0.
func broken(server *httptest.Server, path string) (status *atomic.Int32) {
	status = new(atomic.Int32)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := status.Load(); code != 0 && r.URL.Path == path {
			w.WriteHeader(int(code))
			return
		}
		inner.ServeHTTP(w, r)
	})
	return status
}

// A hidden tab asks nothing. A server that is away is asked on, is told of
// only after several tries, and no more once it is back.
func TestInboxLiveOutage(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	down := broken(server, "/eingang/stand")
	requests := counted(server)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()

	b.eval(hideTab + `; ` + look)
	time.Sleep(shownIn)
	if got := requests.of(standAsk); got != 0 {
		t.Errorf("a hidden tab asked %d times", got)
	}
	b.eval(`window.hid = false; ` + look)
	asked := func(n int) {
		t.Helper()
		until(t, func() bool { return requests.of(standAsk) >= n })
		time.Sleep(shownIn)
	}
	asked(1)

	down.Store(http.StatusServiceUnavailable)
	b.eval(look)
	asked(2)
	if b.eval(lostNote+`.hidden`) != true {
		t.Error("one failure is told")
	}
	b.wait(`!` + lostNote + `.hidden`)

	down.Store(0)
	b.eval(look)
	b.wait(lostNote + `.hidden`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	b.eval(look)
	b.wait(said + `.includes("Vorschau fertig: Live")`)
	b.noErrors()
}

// Signed out is no outage: it is said so, and the asking ends.
func TestInboxLiveSignedOut(t *testing.T) {
	demand(t)
	server, _ := inboxWith(t)
	requests := counted(server)
	b := signedIn(t, server, "/eingang")
	b.ready()

	b.call("Network.deleteCookies", map[string]any{"name": "kontor_session", "url": server.URL})
	b.eval(look)
	b.wait(`!` + outNote + `.hidden && ` + outNote + `.textContent.includes("abgemeldet") && ` + lostNote + `.hidden`)
	asked := requests.of(standAsk)
	b.eval(look)
	time.Sleep(shownIn)
	if got := requests.of(standAsk); got != asked {
		t.Errorf("asked %d times after the sign-out", got-asked)
	}
}

// The page is not moved by what bar.js does for the focus when the list renews.
func TestInboxLiveScroll(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()
	b.window(1280, 200)

	b.key("j", 'J', false)
	b.wait(`document.activeElement.dataset.row`)
	b.eval(`scrollTo(0, document.body.scrollHeight)`)
	time.Sleep(shownIn)
	from := b.eval(`scrollY`)
	b.eval(`document.activeElement.dataset.old = "1"; document.querySelector("[data-inbox]").dataset.inbox = "another"; ` + look)
	b.wait(`!document.querySelector("[data-old]")`)
	time.Sleep(shownIn)
	if got := b.eval(`scrollY`); got != from {
		t.Errorf("the page jumped from %v to %v", from, got)
	}
	b.noErrors()
}

// The announcement moves nothing. Measured in the page, not in the window: that
// scrolls to keep a row in place when a block comes above it (inplace.js).
func TestInboxLiveNoShift(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()

	const top = `document.querySelector(".page-title").getBoundingClientRect().top + scrollY`
	from := b.eval(top)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	b.eval(look)
	b.wait(said + `.includes("Vorschau fertig")`)
	if got := b.eval(top); got != from {
		t.Errorf("the heading moved from %v to %v", from, got)
	}
	b.noErrors()
}

// While the list may not be renewed, a change of it is fetched once.
func TestInboxLiveFetchesOnce(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	requests := counted(server)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()

	b.eval(liveRow + `.querySelector("input[name=pick]").click()`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	b.eval(look)
	b.wait(`!document.querySelector("[data-inbox-stale]").hidden`)
	pages := requests.of(pageAsk)
	for range 3 {
		stands := requests.of(standAsk)
		b.eval(look)
		until(t, func() bool { return requests.of(standAsk) > stands })
		time.Sleep(shownIn)
	}
	if got := requests.of(pageAsk); got != pages {
		t.Errorf("the page was fetched %d more times", got-pages)
	}
	b.noErrors()
}

// From three folders on only their number is said; a screen reader hears only
// what is new.
func TestInboxLiveMany(t *testing.T) {
	demand(t)
	d, folders := testkit.Database(t), testkit.Folders(t)
	names := []string{"Ash", "Birch", "Cedar", "Dogwood"}
	for _, name := range names {
		testkit.Album(t, folders, "bootleg/"+name, ".flac", 1)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, sungLyrics{}.songs)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.wait(`document.querySelector('[data-row="bootleg/Ash"]')`)

	preview := func(name string) {
		t.Helper()
		post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/" + name}}, "same-origin")
		until(t, func() bool {
			_, body := get(t, server, "/eingang", "de")
			return strings.Contains(body, `name="folder" value="bootleg/`+name+`"><input type="hidden" name="change"`)
		})
	}
	for _, name := range names[:3] {
		preview(name)
	}
	b.eval(look)
	b.wait(said + `.includes("3 Vorschauen fertig") && !` + said + `.includes("Ash")`)

	b.pointer("mouseMoved", saidNote)
	preview(names[3])
	b.eval(look)
	b.wait(said + `.includes("4 Vorschauen fertig")`)
	b.wait(`document.querySelector("[data-inbox-heard]").textContent.trim() === "Vorschau fertig: Dogwood."`)
	b.noErrors()
}

// A page that waits for a search tells of a server that is away, and shows the
// result once it is back.
func TestAwaitOutage(t *testing.T) {
	demand(t)
	server, sources := slowCover(t)
	down := broken(server, coverAt)
	b := signedIn(t, server, coverAt)
	b.wait(`document.querySelector("[data-await]")`)

	down.Store(http.StatusServiceUnavailable)
	b.eval(look)
	b.wait(`!` + lostNote + `.hidden`)
	down.Store(0)
	b.eval(look)
	b.wait(lostNote + `.hidden`)
	close(sources.gate)
	b.wait(`!document.querySelector("[data-await]")`)
}

// The page of the downloads says the same of an outage and of a sign-out.
func TestFetchLiveNotes(t *testing.T) {
	demand(t)
	server := supplied(t)
	down := broken(server, "/nachschub/stand")
	shows(t, server, "<strong>fake</strong>")
	send(t, server.URL, tokens[server], "/einstellungen/plugins/plugin/fake/anmelden", "", nil)
	shows(t, server, "ABCD-EFGH")
	b := signedIn(t, server, "/neues/holen")
	b.wait(`document.readyState === "complete" && window.kontorLive`)

	down.Store(http.StatusServiceUnavailable)
	b.wait(`!` + lostNote + `.hidden`)
	down.Store(0)
	b.eval(look)
	b.wait(lostNote + `.hidden`)
	b.call("Network.deleteCookies", map[string]any{"name": "kontor_session", "url": server.URL})
	b.eval(look)
	b.wait(`!` + outNote + `.hidden && ` + lostNote + `.hidden`)
}
