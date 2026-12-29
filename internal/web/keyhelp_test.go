package web_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// keyedInbox is the inbox with albums to tick and books, open in a browser.
func keyedInbox(t *testing.T) (*chromeTab, *asks) {
	t.Helper()
	demand(t)
	a := newArrivals(t)
	testkit.Album(t, a.music, "bootleg/Live", ".flac", 1)
	testkit.Album(t, a.music, "bootleg/Demo", ".flac", 1)
	server, in := serveInbox(t, a.db, library.New(repos.NewAlbums(a.db), repos.NewMark(a.db), a.music, rules(t)), a.music, nil)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, a.db)
	watching(t, in)
	requests := counted(server)
	b := signedIn(t, server, "/eingang")
	b.ready()
	return b, requests
}

// stroke sends a key as a keyboard does, with what it types and Shift.
func (b *chromeTab) stroke(name string, code int, typed string, shift bool) {
	b.t.Helper()
	params := map[string]any{"type": "keyDown", "key": name, "windowsVirtualKeyCode": code}
	if typed != "" {
		params["text"] = typed
	}
	if shift {
		params["modifiers"] = 8
	}
	b.call("Input.dispatchKeyEvent", params)
	params["type"] = "keyUp"
	delete(params, "text")
	b.call("Input.dispatchKeyEvent", params)
}

const (
	helpOpen  = `document.getElementById("keys")?.open === true`
	helpShown = `[...document.querySelectorAll("#keys li")].filter((li) => li.offsetParent).map((li) => li.textContent.trim()).join(" | ")`
	focused   = `(document.activeElement.dataset.row ?? document.activeElement.tagName)`
)

// "?" lists the keys that work on the page shown, Esc closes and gives the
// focus back; a text field keeps its "?" (Q2-17).
func TestKeyHelpInBrowser(t *testing.T) {
	b, _ := keyedInbox(t)
	// Without motion no page transition, which headless Chromium may abort.
	b.call("Emulation.setEmulatedMedia", map[string]any{"features": []any{map[string]any{"name": "prefers-reduced-motion", "value": "reduce"}}})

	b.key("j", 'J', false)
	row := b.eval(focused)
	b.stroke("?", 191, "?", true)
	b.wait(helpOpen)
	shown, _ := b.eval(helpShown).(string)
	for _, want := range []string{"J K", "Leertaste", "Vorschau für gewählte", "Strg"} {
		if !strings.Contains(shown, want) {
			t.Errorf("inbox lacks %q: %s", want, shown)
		}
	}
	b.stroke("Escape", 27, "", false)
	b.wait("!(" + helpOpen + ")")
	if got := b.eval(focused); got != row {
		t.Errorf("focus: %v, want %v", got, row)
	}

	b.press("[data-help]")
	b.wait(helpOpen)
	b.press("#keys button")
	b.wait("!(" + helpOpen + ")")

	b.eval(`document.querySelector("nav a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector("main input[type=search]")`)
	b.wait(`document.readyState === "complete"`)
	b.eval(`document.querySelector("main input[type=search]").focus()`)
	b.stroke("?", 191, "?", true)
	if b.eval(helpOpen) == true {
		t.Error("opened from a text field")
	}
	b.eval(`document.activeElement.blur()`)
	b.stroke("?", 191, "?", true)
	b.wait(helpOpen)
	shown, _ = b.eval(helpShown).(string)
	if !strings.Contains(shown, "/ ") || strings.Contains(shown, "Leertaste") || strings.Contains(shown, "1–9") {
		t.Errorf("library: %s", shown)
	}

	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": true})
	if b.eval(`document.querySelector("[data-help]").offsetParent === null`) != true {
		t.Error("the button shows on a phone")
	}
	b.noErrors()
}

// Space ticks the row that has the focus and does not scroll; Shift+Enter
// previews the ticked ones (Q2-25).
func TestTickKeysInBrowser(t *testing.T) {
	b, requests := keyedInbox(t)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 300, "deviceScaleFactor": 1, "mobile": false})

	const box = liveRow + `.querySelector("input[name=pick]")`
	b.eval(liveRow + `.focus()`)
	time.Sleep(time.Second) // the scroll to the row is over
	before := b.eval(`scrollY`)
	b.stroke(" ", 32, " ", false)
	time.Sleep(time.Second) // and one by Space would be
	if got := b.eval(`scrollY`); got != before {
		t.Errorf("scrolled from %v to %v", before, got)
	}
	b.wait(box + `.checked`)
	b.stroke(" ", 32, " ", false)
	b.wait("!" + box + `.checked`)

	b.stroke(" ", 32, " ", false)
	b.wait(box + `.checked`)
	b.stroke("Enter", 13, "\r", true)
	for end := time.Now().Add(browserWait); requests.of("POST /eingang/vorschau-alle") == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Shift+Enter asked for no preview")
		}
	}
	if got := requests.of("POST /eingang/vorschau"); got != 0 {
		t.Errorf("a preview of the row too: %d", got)
	}
	b.noErrors()
}

// The browser keeps the lane of an upload, and only its sentence shows (Q2-20).
func TestLaneKeptInBrowser(t *testing.T) {
	b, _ := keyedInbox(t)

	const lane = `document.querySelector("[data-lane]")`
	const hints = `[...document.querySelectorAll("[data-lane-hint]")].filter((hint) => !hint.hidden).map((hint) => hint.dataset.laneHint).join()`
	b.eval(lane + `.value = "bootleg"; ` + lane + `.dispatchEvent(new Event("change", {bubbles: true}))`)
	b.eval(`window.old = true; location.reload()`)
	b.wait(`!window.old && document.readyState === "complete" && ` + lane)
	if got := b.eval(lane + `.value + " " + ` + hints); got != "bootleg bootleg" {
		t.Errorf("after a reload: %v", got)
	}
	b.noErrors()
}

// What the page says after an upload names no other lane than the chosen one
// (Q2-20).
func TestUploadSaidOfItsLane(t *testing.T) {
	server, _, _ := uploadSite(t)

	for lane, want := range map[string]struct{ has, lacks []string }{
		"preview": {nil, []string{"Bootlegs", "Nochmal suchen"}},
		"bootleg": {[]string{"Bootlegs"}, []string{"Nochmal suchen"}},
		"prepare": {[]string{"Nochmal suchen"}, []string{"Bootlegs"}},
	} {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/eingang/hochladen", io.NopCloser(bytes.NewBufferString(formOf(lane, "Fog "+lane, "01.flac=one"))))
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()

		_, page := get(t, server, res.Header.Get("Location"), "de")
		_, said, found := strings.Cut(page, `role="status">Hochgeladen.`)
		if !found {
			t.Fatalf("%s: nothing said at %s", lane, res.Header.Get("Location"))
		}
		said, _, _ = strings.Cut(said, "</p>")
		for _, has := range want.has {
			if !strings.Contains(said, has) {
				t.Errorf("%s: lacks %q: %s", lane, has, said)
			}
		}
		for _, lacks := range want.lacks {
			if strings.Contains(said, lacks) {
				t.Errorf("%s: names %q: %s", lane, lacks, said)
			}
		}
	}
}

// The comparison of albums there twice names the files beside the music.
func TestTwiceNamesFiles(t *testing.T) {
	w := doubleAlbums(t)
	if _, at := postLocation(t, w.server, "/wartung/doppelte/alben", url.Values{}); at != "/durchgang" {
		t.Fatal(at)
	}
	if preview := w.stage(t, albumcare.StagePlanned); !strings.Contains(preview, "notes.txt") {
		t.Error("the other file has no name")
	}
	// The other album may hold the same file: it is not "only here".
	if preview := w.stage(t, albumcare.StagePlanned); !strings.Contains(preview, `<th scope="row">Weitere Dateien</th>`) {
		t.Error("no row of its own for the other files")
	}
}

// Under a tab, and once the list renewed itself, "?" names the keys of the
// rows that are there.
func TestKeyHelpOfRowsInBrowser(t *testing.T) {
	b, _ := keyedInbox(t)

	b.eval(`window.old = true; location.search = "?art=hoerbuecher"`)
	b.wait(`!window.old && document.readyState === "complete"`)
	b.eval(`document.getElementById("keys").showModal()`)
	if shown, _ := b.eval(helpShown).(string); !strings.Contains(shown, "Hörbuch öffnen") || strings.Contains(shown, "Leertaste") || strings.Contains(shown, "1–9") {
		t.Errorf("books: %s", shown)
	}
	if how, _ := b.eval(`document.querySelector("p.keys").textContent`).(string); strings.Contains(how, "Leertaste") {
		t.Errorf("how the inbox works, books: %s", how)
	}

	b.eval(`window.old = true; location.search = "?art=musik"`)
	b.wait(`!window.old && document.readyState === "complete"`)
	b.eval(`document.getElementById("keys").showModal()`)
	if shown, _ := b.eval(helpShown).(string); strings.Contains(shown, "Hörbuch öffnen") || !strings.Contains(shown, "Leertaste") {
		t.Errorf("music: %s", shown)
	}
	b.eval(`document.querySelectorAll("[data-item]").forEach((row) => row.remove())`)
	if shown, _ := b.eval(helpShown).(string); strings.Contains(shown, "Leertaste") || strings.Contains(shown, "Vorschau") {
		t.Errorf("without rows: %s", shown)
	}
	b.noErrors()
}

// The lane in which Kontor stores by itself is chosen anew each time.
func TestLaneAutoNotKeptInBrowser(t *testing.T) {
	b, _ := keyedInbox(t)

	const lane = `document.querySelector("[data-lane]")`
	b.eval(lane + `.value = "auto"; ` + lane + `.dispatchEvent(new Event("change", {bubbles: true}))`)
	b.eval(`window.old = true; location.assign("/eingang?art=")`)
	b.wait(`!window.old && document.readyState === "complete" && ` + lane)
	if got := b.eval(lane + `.value`); got != "preview" {
		t.Errorf("chosen: %v", got)
	}
}
