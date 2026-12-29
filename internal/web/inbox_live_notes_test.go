package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	saidNote = `document.querySelector("[data-inbox-said]")`
	// staysFor is longer than the announcement is shown by itself.
	staysFor = 8 * time.Second
	// tapGap parts the taps of a double tap; staysAfterTap is longer than a
	// tapped note keeps taking clicks.
	tapGap        = 150 * time.Millisecond
	staysAfterTap = time.Second
	// answerLimit is how long an asking may go unanswered (live.js), in ms.
	answerLimit = 20000
)

// pointer sends a mouse event to the middle of what expression finds.
func (b *chromeTab) pointer(kind, expression string) {
	b.t.Helper()
	at := b.eval(`(() => { const r = ` + expression + `.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`).([]any)
	b.mouse(kind, at[0].(float64), at[1].(float64))
}

func (b *chromeTab) mouse(kind string, x, y float64) {
	b.t.Helper()
	b.call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": "left", "clickCount": 1})
}

// The announcement takes the tap on it and leaves; else it goes by itself, but
// not under the pointer or the focus.
func TestInboxLiveNoteCloses(t *testing.T) {
	demand(t)
	server, in := manyInbox(t)
	requests := counted(server)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.window(390, 844)
	b.ready()
	announced := func(folder string) {
		t.Helper()
		post(t, server, "/eingang/vorschau", url.Values{"folder": {folder}}, "same-origin")
		b.eval(look)
		b.wait(`!` + saidNote + `.hidden`)
		time.Sleep(shownIn)
	}

	announced("bootleg/F00")
	hit := `(() => { const n = ` + saidNote + `, r = n.getBoundingClientRect(); return n.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)) })()`
	if b.eval(hit) != true {
		t.Error("a tap goes through the announcement")
	}
	b.pointer("mousePressed", saidNote)
	b.pointer("mouseReleased", saidNote)
	b.wait(saidNote + `.hidden`)
	if got := requests.of("POST /eingang/einlagern"); got != 0 {
		t.Errorf("the tap stored %d folders", got)
	}

	b.mouse("mouseMoved", 0, 0)
	announced("bootleg/F01")
	b.pointer("mouseMoved", saidNote)
	time.Sleep(staysFor)
	if b.eval(saidNote+`.hidden`) != false {
		t.Error("it left under the pointer")
	}
	b.eval(saidNote + `.querySelector("button")?.focus()`)
	b.mouse("mouseMoved", 0, 0)
	time.Sleep(staysFor)
	if b.eval(saidNote+`.contains(document.activeElement) && !`+saidNote+`.hidden`) != true {
		t.Error("it left under the focus, or has no button")
	}
	b.eval(`document.activeElement.blur()`)
	b.wait(saidNote + `.hidden`)
	b.noErrors()
}

// On a phone the notes lie above the bar of the ticked, what plays and the menu.
func TestInboxLiveNotesAbove(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.window(390, 844)
	b.ready()

	b.eval(liveRow + `.querySelector("input[name=pick]").click()`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	b.eval(look)
	b.wait(`!document.querySelector("[data-inbox-stale]").hidden`)

	// covered names what a note lies on or below the upper edge of.
	const covered = `[...document.querySelectorAll(".toast-stack>.toast")].filter((n) => n.offsetHeight).flatMap((n) =>
		["#many", "#player", ".bottom-nav"].map((s) => [s, document.querySelector(s)])
			.filter(([, el]) => el?.offsetHeight && n.getBoundingClientRect().bottom > el.getBoundingClientRect().top)
			.map(([s, el]) => s + " " + Math.round(el.getBoundingClientRect().top) + " < " + Math.round(n.getBoundingClientRect().bottom))).join("; ")`
	check := func(when string) {
		t.Helper()
		time.Sleep(shownIn)
		if got := b.eval(covered); got != "" {
			t.Errorf("%s, covered: %v", when, got)
		}
	}
	check("ticked")
	b.eval(`scrollTo(0, document.body.scrollHeight)`)
	check("at the end of the page")
	b.eval(`scrollTo(0, 0); document.getElementById("player").hidden = false`)
	check("while playing")
	b.noErrors()
}

// manyInbox serves folders of the music, more than a low window shows.
func manyInbox(t *testing.T) (*httptest.Server, *inbox.Service) {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	for i := range 12 {
		testkit.Album(t, folders, fmt.Sprintf("bootleg/F%02d", i), ".flac", 1)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, sungLyrics{}.songs)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	return server, in
}

// The row at the top moves to another block: the page stays with the rows that
// stay, and does not follow it.
func TestInboxLiveAnchor(t *testing.T) {
	demand(t)
	server, in := manyInbox(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.window(1280, 300)
	b.ready()
	b.wait(`document.querySelectorAll("[data-row]").length === 12`)

	row := func(name string) string { return `document.querySelector('[data-row="` + name + `"]')` }
	// moves previews the row at the top, whose next one has to stay.
	moves := func(i int, focus bool) {
		t.Helper()
		at := func(i int) string {
			return b.eval(fmt.Sprintf(`document.querySelectorAll("#arbeit [data-row], #deins [data-row]")[%d].dataset.row`, i)).(string)
		}
		name, next := at(i), at(i+1)
		if focus {
			b.eval(row(name) + `.focus()`)
			time.Sleep(shownIn) // bar.js scrolls to what gets the focus
		}
		// The row above is left under the header, out of sight.
		b.eval(`scrollBy({ top: ` + row(name) + `.getBoundingClientRect().top - 40, behavior: "instant" })`)
		top := row(next) + `.getBoundingClientRect().top`
		from := b.eval(top).(float64)
		b.eval(row(next) + `.dataset.old = "1"`)
		post(t, server, "/eingang/vorschau", url.Values{"folder": {name}}, "same-origin")
		pageHas(t, server, `name="folder" value="`+name+`"><input type="hidden" name="change"`)
		b.eval(look)
		b.wait(`!` + row(next) + `.dataset.old`)
		time.Sleep(shownIn)
		if got := b.eval(top).(float64); got < from-1 || got > from+1 {
			t.Errorf("%s moved away, focused %v: %s went from %v to %v", name, focus, next, from, got)
		}
	}
	moves(2, false)
	moves(4, true)
	b.noErrors()
}

// An asking nobody answers is given up, and the next one is made.
func TestInboxLiveHungRequest(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	var hang atomic.Bool
	release := make(chan struct{})
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/eingang/stand" && hang.CompareAndSwap(true, false) {
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		inner.ServeHTTP(w, r)
	})
	t.Cleanup(func() { close(release) })
	requests := counted(server)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()

	// The limit is noted and cut short, so that the test does not wait for it.
	b.eval(`const real = AbortSignal.timeout.bind(AbortSignal); AbortSignal.timeout = (ms) => { window.limit = ms; return real(500); }`)
	hang.Store(true)
	b.eval(look)
	until(t, func() bool { return !hang.Load() })
	hung := requests.of(standAsk)
	until(t, func() bool { return requests.of(standAsk) > hung })
	if got := b.eval(`window.limit`); got != float64(answerLimit) {
		t.Errorf("given up after %v ms", got)
	}
	b.noErrors()
}

// A second tap right after the first does not reach what lies below; what comes
// meanwhile is shown as ever, and no focus stays on the note that leaves.
func TestInboxLiveDoubleTap(t *testing.T) {
	demand(t)
	server, in := manyInbox(t)
	requests := counted(server)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.window(390, 844)
	b.ready()
	preview := func(name string) {
		t.Helper()
		post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/" + name}}, "same-origin")
		pageHas(t, server, `name="folder" value="bootleg/`+name+`"><input type="hidden" name="change"`)
	}
	announced := func(name string) {
		t.Helper()
		preview(name)
		b.eval(look)
		b.wait(saidNote + `.textContent.includes("` + name + `")`)
		time.Sleep(shownIn)
	}
	center := func() (float64, float64) {
		at := b.eval(`(() => { const r = ` + saidNote + `.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`).([]any)
		return at[0].(float64), at[1].(float64)
	}
	tap := func(x, y float64) {
		b.mouse("mousePressed", x, y)
		b.mouse("mouseReleased", x, y)
	}

	announced("F00")
	x, y := center()
	tap(x, y)
	time.Sleep(tapGap)
	if b.eval(fmt.Sprintf(`%s.contains(document.elementFromPoint(%v, %v))`, saidNote, x, y)) != true {
		t.Error("a second tap reaches what lies below")
	}
	tap(x, y)
	b.wait(saidNote + `.hidden`)
	if got := requests.of("POST /eingang/einlagern"); got != 0 {
		t.Errorf("the double tap stored %d folders", got)
	}

	announced("F01")
	preview("F02")
	b.eval(saidNote + `.querySelector("button").focus()`)
	b.key("Enter", 13, false)
	if b.eval(saidNote+`.contains(document.activeElement)`) != false {
		t.Error("the focus stays on the note that leaves")
	}
	b.eval(look)
	b.wait(saidNote + `.textContent.includes("F02")`)
	time.Sleep(staysAfterTap)
	if b.eval(`!`+saidNote+`.hidden && getComputedStyle(`+saidNote+`).opacity === "1"`) != true {
		t.Error("what came while the last one left is not shown")
	}
	b.noErrors()
}

// In low and narrow windows the notes stay below the header and off the buttons
// of the bar, as far as there is room.
func TestInboxLiveNotesLow(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.ready()
	b.eval(liveRow + `.querySelector("input[name=pick]").click()`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin")
	pageHas(t, server, storeForm)
	b.eval(look)
	b.wait(`!document.querySelector("[data-inbox-stale]").hidden`)

	// off names the notes above the header's lower edge and on a button of the bar.
	const off = `(() => {
		const notes = [...document.querySelectorAll(".toast-stack>.toast")].filter((n) => n.offsetHeight).map((n) => [n.textContent.trim().slice(0, 12), n.getBoundingClientRect()]);
		const head = document.querySelector("body > .nav").getBoundingClientRect().bottom;
		const controls = [...document.querySelectorAll("#many button, #many select")].map((c) => [c.textContent.trim().slice(0, 12), c.getBoundingClientRect()]);
		return notes.flatMap(([name, n]) => [
			...(n.top < head ? [name + ": under the header by " + Math.round(head - n.top)] : []),
			...controls.filter(([, c]) => n.left < c.right && c.left < n.right && n.top < c.bottom && c.top < n.bottom).map(([button]) => name + ": on " + button),
		]).join("; ");
	})()`
	for _, size := range []struct {
		width, height int
		playing       bool
	}{{844, 390, false}, {667, 375, false}, {360, 640, true}, {320, 568, false}} {
		b.window(size.width, size.height)
		b.eval(fmt.Sprintf(`document.getElementById("player").hidden = %v`, !size.playing))
		b.eval(`scrollTo({ top: document.body.scrollHeight, behavior: "instant" })`)
		time.Sleep(shownIn)
		if got := b.eval(off); got != "" {
			t.Errorf("%dx%d playing %v: %v", size.width, size.height, size.playing, got)
		}
	}
	b.noErrors()
}

// Music that starts to play lifts the bar of the ticked; the notes go with it.
func TestInboxLiveNotesPlay(t *testing.T) {
	demand(t)
	server, in := manyInbox(t)
	watching(t, in)
	b := signedIn(t, server, "/eingang")
	b.window(360, 640)
	b.ready()
	b.eval(`document.querySelector("input[name=pick]").click()`)
	post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/F00"}}, "same-origin")
	pageHas(t, server, `name="folder" value="bootleg/F00"><input type="hidden" name="change"`)
	b.eval(look)
	b.wait(`!document.querySelector("[data-inbox-stale]").hidden`)
	time.Sleep(shownIn)

	b.eval(`document.getElementById("player").hidden = false`)
	time.Sleep(shownIn)

	const on = `[...document.querySelectorAll(".toast-stack>.toast")].filter((n) => n.offsetHeight).flatMap((n) => {
		const a = n.getBoundingClientRect();
		return [...document.querySelectorAll("#many button")].filter((c) => { const b = c.getBoundingClientRect(); return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom; })
			.map((c) => n.textContent.trim().slice(0, 12) + " on " + c.textContent.trim().slice(0, 12));
	}).join("; ")`
	if got := b.eval(on); got != "" {
		t.Errorf("covered: %v", got)
	}
	b.noErrors()
}
