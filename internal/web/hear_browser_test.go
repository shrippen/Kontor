package web_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// signedIn opens a browser on a page of the server.
func signedIn(t *testing.T, server *httptest.Server, path string) *chromeTab {
	t.Helper()
	b := openChrome(t)
	b.german()
	b.visit(server, path)
	return b
}

// visit opens a page as the owner.
func (b *chromeTab) visit(server *httptest.Server, path string) {
	b.t.Helper()
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})
	b.call("Page.navigate", map[string]any{"url": server.URL + path})
	b.wait(`document.readyState !== "loading"`) // else a test acts on half a page
}

// noCodec has the browser fail on files until it asks for them converted, as
// one without AAC does.
const noCodec = `{
	const src = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, "src");
	const set = function (url) { src.set.call(this, url.includes("um=1") ? url : "/static/kontor.css") };
	Object.defineProperty(HTMLMediaElement.prototype, "src", { get: src.get, set });
}`

func (b *chromeTab) noErrors() {
	b.t.Helper()
	for _, told := range faults(b.errors) {
		b.t.Error(told)
	}
}

// abortedTransition is what Chromium says of a crossfade between two pages it
// gave up, as the next one came too late for it. No script of a page does that.
const abortedTransition = "InvalidStateError: Transition was aborted because of invalid state"

// faults are the errors that are the page's.
func faults(errors []string) []string {
	var out []string
	for _, told := range errors {
		var event struct {
			Details struct {
				Exception struct{ Description string } `json:"exception"`
			} `json:"exceptionDetails"`
		}
		// What is not an exception has no description and stays.
		if json.Unmarshal([]byte(told), &event) == nil && strings.HasPrefix(event.Details.Exception.Description, abortedTransition) {
			continue
		}
		out = append(out, told)
	}
	return out
}

// press waits for a shown button and clicks it.
func (b *chromeTab) press(selector string) {
	b.t.Helper()
	b.wait(`document.querySelector("` + selector + `") && !document.querySelector("` + selector + `").hidden`)
	b.eval(`document.querySelector("` + selector + `").click()`)
}

func (b *chromeTab) seekTo(second int) {
	b.t.Helper()
	b.eval(`(() => { const r = document.querySelector("#player input"); r.value = ` + strconv.Itoa(second) + `; r.dispatchEvent(new Event("input")); r.dispatchEvent(new Event("change")) })()`)
}

const barTitle = `document.querySelector("#player [data-title]").textContent`

// From one version of a title to the other it goes on at the same place, and
// the bar says which one is heard.
func TestVersionsInBrowser(t *testing.T) {
	demand(t)
	w := doubleAlbums(t)
	for _, name := range []string{"Tide", "Gull"} {
		toneFile(t, filepath.Join(w.dir, "Bo/Sea", name+".flac"), "flac", name, "1")
		toneFile(t, filepath.Join(w.dir, "Cy/Sea", name+".mp3"), "libmp3lame", name, "1")
	}
	for _, do := range []func(context.Context) error{
		func(ctx context.Context) error { _, err := w.lib.Scan(ctx); return err },
		func(ctx context.Context) error { _, err := w.lib.PrintSound(ctx); return err },
	} {
		if err := do(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	postLocation(t, w.server, "/wartung/doppelte/alben", nil)
	w.stage(t, albumcare.StagePlanned)

	b := signedIn(t, w.server, "/durchgang")
	b.eval(`window.addEventListener("error", (e) => console.error(e.message))`)
	b.wait(`document.querySelector("details[data-sounds]")`)
	b.eval(`document.querySelector("details[data-sounds]").open = true`)
	b.press("[data-play='0']")
	b.plays()
	b.wait(barTitle + `.startsWith("Gull · Geht")`)
	b.wait(barArtist + ` !== ""`) // each version has its own, the queue has none
	b.seekTo(20)
	b.wait(seconds + " >= 20")

	b.press("[data-play='1']")
	b.wait(barTitle + `.startsWith("Gull · Bleibt")`)
	b.wait(seconds + " >= 20")
	b.wait(`document.querySelector("[data-play='1']").classList.contains("btn-accent")`)
	b.plays()

	// The pair searched anew has other files: none of them is heard yet, and a
	// click does not go on at the place of the old.
	b.eval(anew("details[data-sounds]", `for (const t of list.tracks) t.src += "&neu=1"`))
	b.wait(`!document.querySelector("[data-play='1']").classList.contains("btn-accent")`)
	b.wait(`!document.querySelector("details[data-sounds] tr[aria-current]")`)
	b.press("[data-play='0']")
	b.wait(barTitle + `.startsWith("Gull · Geht")`)
	b.wait(seconds + " < 10")
	b.press("[data-play='1']")

	// On a phone the buttons name the side themselves and keep apart.
	b.window(390, 844)
	b.wait(`[...document.querySelectorAll("details[data-sounds] td")].every((td) => getComputedStyle(td, "::before").content === "none")`)
	b.wait(apart)
	b.window(1280, 800)

	// "Next" is the next title, in the version heard.
	b.press("#player [data-do=next]")
	b.wait(barTitle + `.startsWith("Tide · Bleibt")`)
	b.wait(seconds + " < 10")
	b.wait(`document.querySelector("#player [data-do=next]").disabled`)

	// The page of the same recording in several files switches the same way.
	b.call("Page.navigate", map[string]any{"url": w.server.URL + "/wartung/doppelte"})
	b.press("section[data-sounds] [data-play='0']")
	b.plays()
	b.seekTo(20)
	b.wait(seconds + " >= 20")
	b.press("section[data-sounds] [data-play='1']")
	b.wait(barTitle + `.includes("Cy/Sea")`)
	b.wait(seconds + " >= 20")
	b.wait(`document.querySelector("#player [data-do=next]").disabled`)
	b.noErrors()
}

// apart is true while no two shown play buttons of the list overlap.
const apart = `[...document.querySelectorAll("details[data-sounds] td [data-play]")].map((b) => b.getBoundingClientRect())
	.every((a, i, all) => all.slice(i + 1).every((b) => a.right <= b.left || b.right <= a.left || a.bottom < b.top || b.bottom < a.top))`

func (b *chromeTab) window(width, height int) {
	b.t.Helper()
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": width < 640})
}

const line = `document.querySelector(".lyrics [aria-current=true]")?.textContent`

const drafts = `Object.keys(sessionStorage).filter((k) => k.startsWith("kontor-lyrics:")).length`

// The line heard is marked, a click on a line plays from it, and times set
// while listening are kept until they are saved.
func TestLyricsInBrowser(t *testing.T) {
	demand(t)
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Sea")
	toneFile(t, filepath.Join(dir, "Harbour.flac"), "flac", "Harbour", "1")
	if err := os.WriteFile(filepath.Join(dir, "Harbour.lrc"), []byte("[00:00.00]one\n[00:20.00]two\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)

	const editor = "/liedtext/Ann/Sea?datei=Harbour.flac"
	b := signedIn(t, server, editor)
	b.wait(`document.querySelector("[data-stamping]") && !document.querySelector("[data-stamping]").hidden`)
	// The title is the main thing here, not the album.
	b.wait(`document.querySelector("[data-play='0']").textContent.trim() === "Titel abspielen"`)
	b.wait(`![...document.querySelectorAll("#view button")].some((b) => b.textContent.includes("Album abspielen"))`)

	b.press("[data-settime]")
	b.wait(`document.querySelector("[data-hint]").textContent.includes("Play") || document.querySelector("[data-hint]").textContent.includes("abspielen")`)

	b.press("[data-play='0']")
	b.plays()
	b.seekTo(30)
	b.wait(seconds + " >= 30")
	b.eval(`(() => { const t = document.querySelector("textarea[name=text]"); const at = t.value.indexOf("three"); t.setSelectionRange(at, at) })()`)
	b.press("[data-settime]")
	b.wait(`/\n\[00:3\d\.\d\d\]three/.test(document.querySelector("textarea[name=text]").value)`)

	// Away and back, the bar open: what was set is there again.
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek"`)
	b.eval(`history.back()`)
	b.wait(`location.pathname.startsWith("/liedtext/")`)
	b.wait(`/\[00:3\d\.\d\d\]three/.test(document.querySelector("textarea[name=text]").value)`)
	b.wait(`!document.querySelector("[data-restored]").hidden`)

	// Preview: the line with its new time is a button that plays from it.
	b.eval(`document.querySelector("form[data-draft] .btn-row:last-child button").click()`)
	b.wait(`document.querySelector("button[data-cue='20.000']")`)
	b.press("button[data-cue='20.000']")
	b.wait(seconds + " >= 20")
	b.wait(line + `?.includes("two")`)
	b.wait(`document.querySelectorAll(".lyrics [aria-current=true]").length === 1`)
	b.press("button[data-cue='0.000']")
	b.wait(line + `?.includes("one")`)

	b.eval(`document.querySelector("form[action*='/liedtext-speichern'] button").click()`)
	b.wait(`location.pathname.startsWith("/liedtexte/")`)
	// The writing is a job: the editor shows the new file only once it is done.
	saved := regexp.MustCompile(`\[00:3\d\.\d\d\]three`)
	until(t, func() bool { return saved.MatchString(page(t, server, editor)) })
	b.call("Page.navigate", map[string]any{"url": server.URL + editor})
	b.wait(`document.querySelector("textarea[name=text]") && /\[00:3\d\.\d\d\]three/.test(document.querySelector("textarea[name=text]").value)`)
	b.wait(`document.querySelector("[data-restored]").hidden`)

	// Signing out forgets what was not saved.
	b.eval(`(() => { const t = document.querySelector("textarea[name=text]"); t.value += "x"; t.dispatchEvent(new Event("input")) })()`)
	b.wait(drafts + " === 1")
	b.eval(`document.querySelector("form[action='/abmelden'] button").click()`)
	b.wait(drafts + " === 0")
	b.noErrors()
}

// A chapter of a book, on the second file too, is heard from its place; also
// where the browser cannot play the file and a click comes before it is asked
// for once more, converted.
func TestChaptersInBrowser(t *testing.T) {
	demand(t)
	for name, script := range map[string]string{"as it is": "", "converted": noCodec} {
		t.Run(name, func(t *testing.T) {
			server, _, _ := chapterSite(t)
			b := openChrome(t)
			b.call("Page.enable", nil)
			b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": script})
			b.visit(server, "/hoerbuecher/Novels/buch/Ann/Fog")
			b.hearChapters()
		})
	}
}

func (b *chromeTab) hearChapters() {
	b.t.Helper()
	b.window(1280, 800)
	b.press("[data-load]")
	b.wait(`document.querySelector("[data-cue]")?.closest("td").getBoundingClientRect().width < 100`)

	// The bar names the chapter, a new one as it begins.
	b.press("[data-cue='0.000'][data-track='0']")
	b.wait(barTitle + ` === "Fog · Tones"`)
	// A book has its author there, and without a cover nothing in its place.
	b.wait(barArtist + ` === "Cy"`)
	b.wait(noCover)
	b.seekTo(31)
	b.wait(barTitle + ` === "Sea · Tones"`)
	b.press("[data-cue='0.000'][data-track='0']")
	b.wait(barTitle + ` === "Fog · Tones"`)

	b.press("[data-cue='30.000']")
	b.wait(seconds + " >= 30")
	// The button of the chapter heard shows "pause", and pauses.
	b.wait(pausing("[data-cue='30.000']"))
	b.press("[data-cue='30.000']")
	b.wait(`!(` + pausing("[data-cue='30.000']") + `)`)
	b.wait(`document.querySelector("[data-cue='30.000']").classList.contains("btn-accent")`)
	b.press("[data-cue='30.000']")
	b.wait(pausing("[data-cue='30.000']"))
	b.wait(`document.querySelector("tr[aria-current=true]").textContent.includes("Sea")`)
	b.press("[data-cue='0.000'][data-track='1']")
	b.wait(`document.querySelector("tr[aria-current=true]").textContent.includes("Gull")`)
	b.wait(barTitle + ` === "Gull · Tones"`)
	b.wait(seconds + " < 20")
	b.plays()
	b.noErrors()
}

// pausing is true while a button shows "pause".
func pausing(selector string) string {
	return `document.querySelector("` + selector + `").classList.contains("btn-accent") && document.querySelector("` + selector + ` [data-icon=pause]")?.hidden === false`
}

// A track of the inbox is heard; moved away, the bar says it is missing.
func TestInboxInBrowser(t *testing.T) {
	demand(t)
	server, dir := hearInbox(t)
	b := signedIn(t, server, "/eingang")
	b.eval(`window.addEventListener("error", (e) => console.error(e.message))`)
	b.wait(`document.querySelector("details.actions")`)
	b.eval(`document.querySelector("details.actions").open = true`)
	b.press("[data-load]")
	b.press("[data-play='0']")
	b.plays()
	b.wait(`document.querySelector("tr[aria-current=true] [data-play='0']")`)

	// A list of the same folder in another order, as the page to assign the
	// files has: the file heard is marked, not its old place.
	b.eval(anew("[data-sounds]", `list.tracks.reverse()`))
	b.wait(`document.querySelector("[data-play='1']").classList.contains("btn-accent")`)
	b.wait(`!document.querySelector("[data-play='0']").classList.contains("btn-accent")`)
	b.press("[data-play='0']")
	b.wait(`window.kontorHeard().src.includes("CD2")`)
	b.eval(anew("[data-sounds]", `list.tracks.reverse()`))

	// The other track plays meanwhile: the button of the one that plays only
	// pauses it, and what the browser has already is never asked for again.
	b.press("[data-play='0']")
	b.wait(`!window.kontorHeard().src.includes("CD2")`)
	if err := os.Remove(filepath.Join(dir, "CD2", oddTrack)); err != nil {
		t.Fatal(err)
	}
	b.press("[data-play='1']")
	b.wait(`/fehlt|missing/.test(document.querySelector("#player [data-status]").textContent)`)
}

// anew replaces the queue of a list by a changed one, as a page loaded again
// would bring it.
func anew(box, change string) string {
	return `(() => { const q = document.querySelector("` + box + ` [data-queue]"); const list = JSON.parse(q.dataset.queue); ` + change + `;
		const n = q.cloneNode(true); n.dataset.queue = JSON.stringify(list); q.replaceWith(n); dispatchEvent(new Event("pageshow")) })()`
}
