package web_test

import (
	"database/sql"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// wallSite has albums of two decades, two qualities and two reaches of
// lyrics, half of each name "Alpha" or "Beta".
func wallSite(t *testing.T, count int) (*httptest.Server, *sql.DB) {
	t.Helper()
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for i := range count {
		a := model.Album{Folder: fmt.Sprintf("A/%03d", i), Artist: []string{"Alpha", "Beta"}[i%2], Title: fmt.Sprintf("T%03d", i),
			Year: 1990 + 10*(i/2%2), Codec: []string{"flac", "mp3"}[i/4%2], Tracks: 1, Genre: []string{"Rock; Pop & Soul", "jazz", "Jazz", ""}[i/2%4]}
		if i%3 == 0 {
			a.Lyrics, a.Synced = 1, 1
		}
		entries = append(entries, model.Entry{Album: a})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	return serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))), d
}

var (
	facetLink = regexp.MustCompile(`<a href="(\?[^"]*)">[^<]*<small>(\d+)</small></a>`)
	foundText = regexp.MustCompile(`aria-live="polite">(\d+) Alben<`)
)

// The number beside a filter is what a click on it shows, with a search, other
// filters and the picked view.
func TestFacetCounts(t *testing.T) {
	server, d := wallSite(t, 24)
	if err := repos.NewAlbums(d).Pick([]string{"A/000", "A/001", "A/002", "A/007", "A/012"}); err != nil {
		t.Fatal(err)
	}

	for _, address := range []string{"", "?q=alpha", "?q=alpha&jahrzehnt=1990", "?qualitaet=hires&texte=none", "?q=beta&nur=1", "?nur=1&jahrzehnt=2000", "?q=nothing", "?genre=jazz&q=alpha", "?genre=polka"} {
		_, body := get(t, server, "/bibliothek"+address, "de")
		links := facetLink.FindAllStringSubmatch(body, -1)
		if len(links) == 0 {
			t.Fatal("no filters:", body)
		}
		for _, link := range links {
			to := html.UnescapeString(link[1])
			// The picked view drops search and filters; its number is all of the pick.
			_, shown := get(t, server, "/bibliothek"+to, "de")
			if got := foundText.FindStringSubmatch(shown); got == nil || got[1] != link[2] {
				t.Errorf("%q: %s says %s and shows %v", address, to, link[2], got)
			}
		}
	}

	_, body := get(t, server, "/bibliothek?q=alpha", "de")
	if !strings.Contains(body, "jahrzehnt=1990&amp;q=alpha\">1990er<small>6</small>") {
		t.Error("the search does not count:", body)
	}
}

// Albums are filtered by genre, however it is spelled; the page of an album and
// the statistics lead there.
func TestWallGenre(t *testing.T) {
	server, _ := wallSite(t, 24)
	_, body := get(t, server, "/bibliothek?genre=JAZZ", "de")
	if got := foundText.FindStringSubmatch(body); got == nil || got[1] != "12" {
		t.Errorf("Jazz and jazz: %v albums, want 12", got)
	}
	body = html.UnescapeString(body)
	for _, part := range []string{`<a href="?" aria-current="true">Jazz<small>12</small>`, `name="genre" value="JAZZ"`, `href="?genre=Pop+%26+Soul">Pop & Soul<small>6</small>`} {
		if !strings.Contains(body, part) {
			t.Errorf("no %s", part)
		}
	}

	link := `href="/bibliothek?genre=Pop+%26+Soul"`
	for _, page := range []string{"/album/A/000", "/auswertung"} {
		if _, body := get(t, server, page, "de"); !strings.Contains(html.UnescapeString(body), link) {
			t.Errorf("%s does not lead to the genre", page)
		}
	}
	// One without albums is still shown, to be taken away.
	if _, body := get(t, server, "/bibliothek?genre=polka", "de"); !strings.Contains(body, `<a href="?" aria-current="true">polka<small>0</small>`) {
		t.Error("the genre set is not among the filters")
	}
}

// The bar says how many of the picked are not to be seen; the view of the
// picked shows exactly them, each to be dropped, whatever was filtered.
func TestPickedView(t *testing.T) {
	server, d := wallSite(t, 8)

	if _, body := get(t, server, "/bibliothek", "de"); strings.Contains(body, "nur=1") {
		t.Error("an entry without a pick:", body)
	}
	if err := repos.NewAlbums(d).Pick([]string{"A/000", "A/001", "A/002"}); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, "/bibliothek?q=alpha&jahrzehnt=1990", "de")
	if !strings.Contains(body, "3 Alben ausgewählt, 2 davon hier nicht zu sehen") {
		t.Error("hidden ones not told:", body)
	}
	if !strings.Contains(body, `<a href="?nur=1">Ausgewählt<small>3</small></a>`) {
		t.Error("no entry that drops the search:", body)
	}

	_, body = get(t, server, "/bibliothek?nur=1", "de")
	for _, want := range []string{`<a href="?" aria-current="true">Ausgewählt`, "Auswahl aufheben", "3 Alben ausgewählt</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in the view:\n%s", want, body)
		}
	}
	if n := strings.Count(body, `aria-pressed="true"`); n != 3 || strings.Contains(body, `name="alle"`) {
		t.Errorf("%d buttons to drop: %s", n, body)
	}

	// Each album has its button there: the head offers none for them.
	if strings.Contains(body, ">Auswählen</a>") || strings.Contains(body, ">Auswählen beenden</a>") {
		t.Error("a button without effect:", body)
	}

	// The view stays while something is in it, and ends with the last.
	code, at := postLocation(t, server, "/auswahl?nur=1", url.Values{"album": {"A/000"}, "wie": {"weg"}, "stelle": {"a-0"}})
	if code != http.StatusSeeOther || at != "/bibliothek?nur=1#a-0" {
		t.Errorf("after one: %d to %s", code, at)
	}
	if _, at := postLocation(t, server, "/auswahl?nur=1", url.Values{"leeren": {"1"}}); at != "/bibliothek?" {
		t.Errorf("after all: %s", at)
	}
}

// Nothing picked, nothing to let go. The Shift key is told apart, as a touch
// screen has none.
func TestPickHints(t *testing.T) {
	server, d := wallSite(t, 8)

	const drop = `name="alle" value="weg"`
	if _, body := get(t, server, "/bibliothek?auswahl=1", "de"); strings.Contains(body, drop) || !strings.Contains(body, `<span class="mouse-only">`) {
		t.Error("picking without a pick:", body)
	}

	if err := repos.NewAlbums(d).Pick([]string{"A/000"}); err != nil {
		t.Fatal(err)
	}
	has(t, server, "/bibliothek?auswahl=1", drop)
	if _, body := get(t, server, "/bibliothek?auswahl=1&q=beta", "de"); strings.Contains(body, drop) {
		t.Error("nothing of the search is picked, yet it can be let go")
	}
}

// On a wide screen the covers run on into the margin. The filters of the music
// stand there once they fit, so that the covers begin below the title; those of
// other pages stay. Nothing is cut off at the side.
func TestWallWide(t *testing.T) {
	demand(t)
	d := testkit.Database(t)
	var entries []model.Entry
	for i := range 30 {
		name := fmt.Sprintf("T%02d", i)
		entries = append(entries, model.Entry{Album: model.Album{Folder: "Ann/" + name, Artist: "Ann", Title: name, Codec: "flac", Tracks: 1}})
		book := model.BookEntry{Folder: "Ann/" + name, Format: "m4b", Audio: 1, Book: model.Book{Title: name, Authors: []string{"Ann"}}}
		if err := repos.NewBooks(d, "novels").Put(book); err != nil {
			t.Fatal(err)
		}
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t)))
	b := signedIn(t, server, "/bibliothek")

	// How far the filters and the covers go beyond the head, -1: inside; then the px cut off at the side.
	const beyond = `(() => {
		const at = (s) => document.querySelector(s)?.getBoundingClientRect(), head = at(".page-head"), side = at(".filter-side"), wall = at(".cover-wall");
		const way = (px) => Math.abs(px) < 2 ? 0 : Math.sign(px);
		return [side && way(head.left - side.left), wall && way(head.left - wall.left), wall && way(wall.right - head.right), Math.max(0, document.documentElement.scrollWidth - innerWidth)].join();
	})()`
	for _, c := range []struct {
		page  string
		width int
		want  string
	}{
		{"/bibliothek", 1280, "0,-1,0,0"}, {"/bibliothek", 1440, "0,-1,1,0"}, {"/bibliothek", 1780, "1,0,1,0"}, {"/bibliothek", 1920, "1,0,1,0"},
		{"/hoerbuecher/novels", 1280, ",0,0,0"}, {"/hoerbuecher/novels", 1920, ",1,1,0"}, {"/wartung", 1920, "0,,,0"},
	} {
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": c.width, "height": 900, "deviceScaleFactor": 1, "mobile": false})
		b.visit(server, c.page)
		b.wait(`document.readyState === "complete"`)
		if got := b.eval(beyond); got != c.want {
			t.Errorf("%s at %d px: %v, want %s", c.page, c.width, got, c.want)
		}
	}
	b.noErrors()
}

const searchBox = `document.querySelector("form[data-typing] input[type=search]")`

// typeText types into what has the focus.
func (b *chromeTab) typeText(text string) { b.call("Input.insertText", map[string]any{"text": text}) }

// focusSearch puts the cursor into the search of the page.
func (b *chromeTab) focusSearch() {
	b.t.Helper()
	b.wait(searchBox + ` && document.readyState === "complete"`)
	b.eval(searchBox + `.focus()`)
}

// The wall searches while it is typed in: field, cursor and text stay, no
// entry of the history is added, and what plays goes on.
func TestTypingInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := soundSite(t)
	requests := counted(server)
	b := signedIn(t, server, "/album/Cy/Tones%20&%20more")
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`window.loadedOnce = true; document.querySelector("[data-queue]").click()`)
	b.plays()
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector(".cover-wall")`)
	b.focusSearch()
	entries := b.eval(`history.length`)

	const found = `document.querySelector("[data-part=found]").textContent.trim()`
	b.typeText("zzz")
	b.wait(found + ` === "0 Alben" && !document.querySelector(".cover-wall")`)
	b.wait(`[...document.querySelectorAll("#filter small")].every((n) => n.textContent === "0")`)
	b.wait(`new URLSearchParams(location.search).get("q") === "zzz"`)
	b.wait(searchBox + ` === document.activeElement && ` + searchBox + `.value === "zzz"`)

	// The cursor stays where it was, also in the middle.
	b.eval(searchBox + `.setSelectionRange(1, 3)`)
	b.typeText("on")
	b.wait(found + ` === "0 Alben" && new URLSearchParams(location.search).get("q") === "zon"`)
	b.wait(searchBox + `.selectionStart === 3 && document.activeElement === ` + searchBox)

	b.eval(searchBox + `.select()`)
	b.typeText("ton")
	b.wait(found + ` === "1 Alben" && document.querySelector(".cover-wall")`)

	// Enter searches in place.
	b.typeText("es")
	b.key("Enter", 13, false)
	b.wait(`new URLSearchParams(location.search).get("q") === "tones" && document.activeElement === ` + searchBox)
	if got := b.eval(`history.length`); got != entries {
		t.Errorf("history grew from %v to %v", entries, got)
	}
	b.plays()
	b.wait(`window.loadedOnce`)
	if got := requests.of("GET /bibliothek"); got > 6 {
		t.Errorf("asked %d times", got)
	}

	// Back leaves the wall, and forward shows it as searched.
	b.eval(`history.back()`)
	b.wait(`location.pathname.startsWith("/album/")`)
	b.eval(`history.forward()`)
	b.wait(`location.search.includes("q=tones") && ` + searchBox + `?.value === "tones" && document.querySelector(".cover-wall")`)
	b.noErrors()
}

// An answer that comes after more was typed is dropped.
func TestTypingLateAnswer(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 8)
	gate, asked := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "alpha" {
			close(asked)
			<-gate // answered even if the browser gave up
		}
		inner.ServeHTTP(w, r)
	})
	b := signedIn(t, server, "/bibliothek")
	b.focusSearch()

	b.typeText("alpha")
	select {
	case <-asked:
	case <-time.After(browserWait):
		t.Fatal("not asked")
	}
	b.typeText(" t001")
	release()
	b.wait(`document.querySelector("[data-part=found]").textContent.trim() === "0 Alben"`)
	time.Sleep(settle)
	b.wait(`document.querySelector("[data-part=found]").textContent.trim() === "0 Alben" && ` + searchBox + `.value === "alpha t001"`)
	b.noErrors()
}

// holdFirst keeps the first request that fits back until release is called;
// asked is closed when it has come.
func holdFirst(t *testing.T, server *httptest.Server, fits func(*http.Request) bool) (asked chan struct{}, release func()) {
	t.Helper()
	asked, gate := make(chan struct{}), make(chan struct{})
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	var taken atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fits(r) && taken.CompareAndSwap(false, true) {
			close(asked)
			<-gate
		}
		inner.ServeHTTP(w, r)
	})
	return asked, release
}

func searchFor(text string) func(*http.Request) bool {
	return func(r *http.Request) bool { return r.URL.Path == "/bibliothek" && r.URL.Query().Get("q") == text }
}

func awaited(t *testing.T, asked chan struct{}) {
	t.Helper()
	select {
	case <-asked:
	case <-time.After(browserWait):
		t.Fatal("not asked")
	}
}

const (
	foundNow   = `document.querySelector("[data-part=found]").textContent.trim()`
	allLocked  = `[...document.querySelectorAll("button[name=alle]")].map((b) => b.disabled).join()`
	lostHidden = `document.querySelector("#view [data-live-lost]")?.hidden`
	outHidden  = `document.querySelector("#view [data-live-out]")?.hidden`
)

// A search that fails is told and asked again by itself; until the list fits
// the text, nobody can pick "all" of it.
func TestTypingFails(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 8)
	if err := repos.NewAlbums(d).Pick([]string{"A/000"}); err != nil { // else there is no button to deselect
		t.Fatal(err)
	}
	var down atomic.Bool
	inner := server.Config.Handler
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() && r.URL.Path == "/bibliothek" {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		inner.ServeHTTP(w, r)
	})
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()

	down.Store(true)
	b.typeText("alpha")
	b.wait(allLocked + ` === "true,true"`)
	b.wait(lostHidden + ` === false`)
	down.Store(false)
	b.wait(foundNow + ` === "4 Alben" && ` + lostHidden + ` === true && ` + allLocked + ` === "false,false"`)

	// Signed out, and in again.
	b.call("Network.clearBrowserCookies", nil)
	b.typeText(" t000")
	b.wait(outHidden + ` === false && ` + allLocked + ` === "true,true"`)
	b.call("Network.setCookie", map[string]any{"name": "kontor_session", "value": tokens[server], "url": server.URL})
	b.wait(foundNow + ` === "1 Alben" && ` + outHidden + ` === true`)
}

// Back before the answer: it does not take the address of the page gone to.
func TestTypingThenBack(t *testing.T) {
	demand(t)
	server, _, _ := soundSite(t)
	var leaving atomic.Bool
	page, showPage := holdFirst(t, server, func(r *http.Request) bool { return leaving.Load() && strings.HasPrefix(r.URL.Path, "/album/") })
	search, answer := holdFirst(t, server, searchFor("ton"))
	b := signedIn(t, server, "/album/Cy/Tones%20&%20more")
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`document.querySelector("[data-queue]").click()`)
	b.plays()
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector(".cover-wall")`)
	b.focusSearch()

	b.typeText("ton")
	awaited(t, search)
	leaving.Store(true)
	b.eval(`history.back()`)
	awaited(t, page)
	answer()
	time.Sleep(settle)
	if got := b.eval(`location.pathname`); !strings.HasPrefix(got.(string), "/album/") {
		t.Errorf("the address is %v", got)
	}
	showPage()
	b.wait(`document.querySelector("[data-queue]") && location.pathname.startsWith("/album/")`)
	b.noErrors()
}

// The focus on a filter stays on it when the answer comes.
func TestTypingKeepsFocus(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 8)
	asked, release := holdFirst(t, server, searchFor("alpha"))
	b := signedIn(t, server, "/bibliothek")
	b.focusSearch()

	const missing = `[...document.querySelectorAll("#filter a")].find((a) => a.textContent.startsWith("Fehlen"))`
	b.typeText("alpha")
	awaited(t, asked)
	b.eval(missing + `.focus()`)
	release()
	b.wait(foundNow + ` === "4 Alben"`)
	b.wait(`document.activeElement === ` + missing)
	b.noErrors()
}

// A click on a cover picks the album in place, one with Shift all between it and
// the last; what is picked is told at once, and the page stays.
func TestPickByCover(t *testing.T) {
	demand(t)
	server, d := wallSite(t, 12)
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()
	b.eval(`window.old = true`)
	const covers = `[...document.querySelectorAll(".cover-wall button.cover")]`
	click := func(at int, shift bool) {
		b.eval(fmt.Sprintf(covers+`[%d].dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true, shiftKey: %t}))`, at, shift))
	}
	picked := func(want int) {
		t.Helper()
		b.wait(fmt.Sprintf(covers+`.filter((c) => c.getAttribute("aria-pressed") === "true").length === %d`, want))
		b.wait(fmt.Sprintf(`document.querySelector(".bulk-bar .n").textContent.startsWith("%d A")`, want))
		folders, err := repos.NewAlbums(d).Picked()
		if err != nil || len(folders) != want {
			t.Errorf("%d kept, want %d: %v", len(folders), want, err)
		}
	}

	click(2, false)
	picked(1)
	click(6, true)
	picked(5)
	click(4, false)
	picked(4)
	click(2, true)
	picked(2)
	if b.eval(`window.old`) != true {
		t.Error("the page was loaded anew")
	}
	b.noErrors()
}

// An album picked before the answer takes the typed text along.
func TestTypingThenPick(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 8)
	asked, _ := holdFirst(t, server, searchFor("alpha"))
	b := signedIn(t, server, "/bibliothek?auswahl=1")
	b.focusSearch()

	b.typeText("alpha")
	awaited(t, asked)
	b.eval(`window.old = true; document.querySelector("button[name=wie]").click()`)
	b.wait(`!window.old && ` + searchBox + `?.value === "alpha" && ` + foundNow + ` === "4 Alben"`)
	b.wait(`document.querySelectorAll("form [aria-pressed=true]").length === 1`)
	b.noErrors()
}

// A pick from a later page of the old list comes to the first of the new one.
func TestTypingThenPickPage(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 400)
	asked, _ := holdFirst(t, server, searchFor("alpha"))
	b := signedIn(t, server, "/bibliothek?auswahl=1&seite=3")
	b.focusSearch()

	b.typeText("alpha")
	awaited(t, asked)
	b.eval(`window.old = true; document.querySelector("button[name=wie]").click()`)
	b.wait(`!window.old && ` + searchBox + `?.value === "alpha"`)
	b.wait(`!new URL(location.href).searchParams.has("seite") && !location.hash`)
	b.noErrors()
}
