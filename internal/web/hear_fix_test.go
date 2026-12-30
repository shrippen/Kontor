package web_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	lyricEditor = "/liedtext/Ann/Sea?datei=Harbour.flac"
	draftKey    = "kontor-lyrics:Ann/Sea/Harbour.flac"
	words       = `document.querySelector("form[data-draft] textarea[name=text]").value`
	ready       = `document.querySelector("[data-stamping]") && !document.querySelector("[data-stamping]").hidden`
)

// lyricSite is an album of one title of 40 seconds with these lyrics.
func lyricSite(t *testing.T, lrc string) *httptest.Server {
	t.Helper()
	demand(t)
	d, folders := testkit.Database(t), testkit.Folders(t)
	dir := filepath.Join(folders[model.RootLibrary], "Ann/Sea")
	toneFile(t, filepath.Join(dir, "Harbour.flac"), "flac", "Harbour", "1")
	if err := os.WriteFile(filepath.Join(dir, "Harbour.lrc"), []byte(lrc), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, lib, folders, nil)
	return server
}

// write puts a text into the field, as typed, with the cursor at its begin.
func (b *chromeTab) write(text string) {
	b.t.Helper()
	b.eval("(() => { const t = document.querySelector(\"form[data-draft] textarea[name=text]\"); t.value = `" + text + "`; t.setSelectionRange(0, 0); t.dispatchEvent(new Event(\"input\")) })()")
}

// A preview that shifts the times is not undone by the draft of before.
func TestShiftedDraftInBrowser(t *testing.T) {
	server := lyricSite(t, "[00:00.00]one\n")
	b := signedIn(t, server, lyricEditor)
	b.wait(ready)
	b.write("[00:00.00]one\n[00:20.00]two")
	b.eval(`document.querySelector("input[name=um]").value = "5"`)
	b.eval(`document.querySelector("form[data-draft] .btn-row:last-child button").click()`)
	b.wait(`document.querySelector("form[data-unsaved]") && ` + ready)
	b.wait(words + `.startsWith("[00:05.00]one")`)
	b.wait(`document.querySelector("[data-restored]").hidden`)
	b.noErrors()
}

// Shifted back to what the file has, the draft shifted before is over, too.
func TestShiftedBackInBrowser(t *testing.T) {
	server := lyricSite(t, "[00:05.00]one\n")
	b := signedIn(t, server, lyricEditor)
	b.wait(ready)
	for _, step := range []struct{ by, want string }{{"1", "[00:06.00]one"}, {"-1", "[00:05.00]one"}} {
		b.eval(`document.querySelector("main").dataset.old = "1"; document.querySelector("input[name=um]").value = "` + step.by + `"`)
		b.eval(`document.querySelector("form[data-draft] .btn-row:last-child button").click()`)
		b.wait(`!document.querySelector("[data-old]") && ` + ready)
		b.wait(words + `.startsWith("` + step.want + `") && document.querySelector("[data-restored]").hidden`)
	}
	b.wait(`sessionStorage.getItem("` + draftKey + `") === null`)
	b.noErrors()
}

// What was typed after a preview stays: when its page is loaded anew, when the
// browser goes back, and when a second preview is asked for before the first
// is there.
func TestTypedAfterPreviewInBrowser(t *testing.T) {
	const press = `document.querySelector("form[data-draft] .btn-row:last-child button").click()`
	const unload = `document.querySelector("main").dataset.old = "1"; `
	const loaded = `!document.querySelector("[data-old]") && ` + ready
	restored := func(text string) string {
		return loaded + ` && ` + words + `.startsWith("` + text + `") && !document.querySelector("[data-restored]").hidden`
	}
	open := func(t *testing.T) *chromeTab {
		b := signedIn(t, lyricSite(t, "[00:00.00]one\n"), lyricEditor)
		b.wait(ready)
		b.write("[00:00.00]first")
		return b
	}

	for name, leave := range map[string]string{"loaded anew": unload + `location.reload()`, "back": unload + `history.back()`} {
		t.Run(name, func(t *testing.T) {
			b := open(t)
			// Sent by a script before the page is loaded, the preview would take
			// its place in the history, and "back" lead out of Kontor.
			b.wait(`document.readyState === "complete"`)
			b.eval(unload + press)
			b.wait(loaded + ` && document.querySelector("form[data-unsaved]")`)
			b.write("[00:00.00]second")
			b.eval(leave)
			b.wait(restored("[00:00.00]second"))
			b.noErrors()
		})
	}

	t.Run("second preview", func(t *testing.T) {
		b := open(t)
		b.press("[data-play='0']") // with the bar open the page is swapped
		b.plays()
		b.eval(`{ const f = window.fetch; window.fetch = async (url, how) => { if (how?.method === "POST") await new Promise((r) => setTimeout(r, 1000)); return f(url, how) } }`)
		b.eval(unload + press)
		b.write("[00:00.00]second")
		b.eval(press)
		b.wait(restored("[00:00.00]second"))
		// Dropped, what the preview shows is still not saved.
		b.press("[data-discard]")
		b.wait(words + `.startsWith("[00:00.00]first") && sessionStorage.getItem("` + draftKey + `")?.includes("first")`)
		b.noErrors()
	})
}

// A draft of a file that has changed since is kept until the owner takes or
// drops it.
func TestStaleDraftInBrowser(t *testing.T) {
	server := lyricSite(t, "[00:00.00]one\n")
	b := signedIn(t, server, lyricEditor)
	b.wait(ready)
	old := `sessionStorage.setItem("` + draftKey + `", JSON.stringify({ stamp: "old", text: "mine" }))`
	stored := `sessionStorage.getItem("` + draftKey + `")`
	stale := `document.querySelector("[data-stale]") && !document.querySelector("[data-stale]").hidden`

	for _, choice := range []string{"data-take", "data-drop"} {
		b.eval(old)
		b.call("Page.navigate", map[string]any{"url": server.URL + lyricEditor})
		b.wait(stale)
		b.wait(words + `.startsWith("[00:00.00]one")`)
		b.wait(stored + `.includes("mine")`)
		b.press("[" + choice + "]")
		b.wait(`document.querySelector("[data-stale]").hidden && !document.querySelector("form[data-draft] textarea[name=text]").readOnly`)
		b.wait(`document.activeElement === document.querySelector("form[data-draft] textarea[name=text]")`)
		if choice == "data-take" {
			b.wait(words + ` === "mine" && ` + stored + `.includes("mine") && !` + stored + `.includes("old")`)
		} else {
			b.wait(words + `.startsWith("[00:00.00]one") && ` + stored + ` === null`)
		}
		b.eval(`sessionStorage.removeItem("` + draftKey + `")`)
	}
	b.noErrors()
}

// heardAt opens the editor with the title stopped 30 seconds into it.
func heardAt(t *testing.T) *chromeTab {
	t.Helper()
	server := lyricSite(t, "[00:00.00]one\n")
	b := signedIn(t, server, lyricEditor)
	b.wait(ready)
	b.press("[data-play='0']")
	b.plays()
	b.press("[data-play='0']") // pause
	b.seekTo(30)
	b.wait(seconds + " >= 30")
	return b
}

// "Set time" changes the one time of a line that is nearest to what is heard.
func TestSetTimeInBrowser(t *testing.T) {
	b := heardAt(t)
	b.write("[00:05.00][00:25.00]chorus")
	b.press("[data-settime]")
	b.wait(`/^\[00:05\.00\]\[00:30\.\d\d\]chorus$/.test(` + words + `)`)
	b.write(" [00:05.00] [00:25.00]chorus") // as the server reads them
	b.press("[data-settime]")
	b.wait(`/^ \[00:05\.00\] \[00:3\d\.\d\d\]chorus$/.test(` + words + `)`)
	b.noErrors()
}

// With the cursor at the very begin the time goes into the first line, also an
// empty one.
func TestSetTimeFirstInBrowser(t *testing.T) {
	b := heardAt(t)
	b.write("\nfoo")
	b.press("[data-settime]")
	b.wait(`/^\[00:30\.\d\d\]\nfoo$/.test(` + words + `)`)
	b.noErrors()
}

// lateChapter has a chapter in "b.m4b" that begins 10 seconds into it: the one
// before runs on into that file.
type lateChapter struct{ threeChapters }

func (l lateChapter) Chapters(ctx context.Context, file string) ([]model.Chapter, error) {
	chapters, err := l.threeChapters.Chapters(ctx, file)
	if filepath.Base(file) == "b.m4b" {
		chapters[0].Start = 10 * 1e9
	}
	return chapters, err
}

// The list has the focus once it is there, and says little.
func TestChapterListInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.press("[data-load]")
	b.wait(`document.querySelector("[data-loaded]").contains(document.activeElement)`)
	b.wait(`!document.querySelector("[data-loaded]").closest("[aria-live]")`)
	b.wait(`(() => { const said = document.querySelector("[data-loader] [role=status]")?.textContent.trim(); return said && said.length < 60 })()`)
	b.noErrors()
}

// A chapter that runs on into the next file stays marked.
func TestChapterRunsOnInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSiteWith(t, lateChapter{})
	b := signedIn(t, server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.press("[data-load]")
	b.press("[data-cue='30.000']")
	b.plays()
	b.press("#player [data-do=next]")
	b.wait(barTitle + ` === "Sea · Tones"`)
	b.wait(`document.querySelector("[data-cue='30.000']").closest("tr").getAttribute("aria-current") === "true"`)
	b.wait(pausing("[data-cue='30.000']"))
	b.noErrors()
}

// A line that runs on behind the bar or the menu of a phone is scrolled to.
func TestFollowInBrowser(t *testing.T) {
	text := ""
	for i := range 40 {
		text += "[00:" + twoDigits(i) + ".00]line " + twoDigits(i) + "\n"
	}
	server := lyricSite(t, text)
	b := signedIn(t, server, "/album/Ann/Sea?reiter=texte")
	b.window(390, 844)
	// The lines are there before the script that plays them.
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.press("button[data-cue='5.000']")
	b.wait(seconds + " >= 5")
	b.press("#player [data-do=toggle]")
	b.seekTo(5)
	b.wait(line + `?.includes("line 05")`)

	// The next line lies behind the upper edge of the bar, this one above it.
	const next = `document.querySelector("button[data-cue='6.000']")`
	const top = `document.querySelector("#player").getBoundingClientRect().top`
	b.eval(`scrollBy(0, ` + next + `.getBoundingClientRect().bottom - ` + top + ` - 20)`)
	b.wait(`document.querySelector("button[data-cue='5.000']").getBoundingClientRect().bottom <= ` + top)
	b.seekTo(6)
	b.wait(next + `.getAttribute("aria-current") === "true"`)
	b.wait(next + `.getBoundingClientRect().bottom <= ` + top)
	b.noErrors()
}

func twoDigits(i int) string { return string([]byte{byte('0' + i/10), byte('0' + i%10)}) }

// The page of a run with the titles of its pairs answers within the budget at
// 3.000 albums, 1.500 of them twice another. Only the pairs of the first page
// have the 12 titles of an album: the others only count, and two are enough.
func TestSpeedTwice(t *testing.T) {
	skipRaced(t)
	const pairs, onPage, titles, others = 1500, 50, 12, 1

	w := manyAlbums(t)
	for i := range pairs {
		count := others
		if i < onPage {
			count = titles
		}
		for _, side := range []string{"Bo", "Cy"} {
			for n := range count {
				title := fmt.Sprintf("T%d-%d", i, n)
				testkit.Audio(t, filepath.Join(w.dir, fmt.Sprintf("%s/%04d", side, i), title+".flac"),
					model.Tags{"ALBUM": {fmt.Sprintf("Sea %d", i)}, "ALBUMARTIST": {side}, "TITLE": {title}})
			}
		}
	}
	if _, err := w.lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.lib.UsePrinter(byTitle{})
	if _, err := w.lib.PrintSound(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := w.care.AskTwice(); err != nil {
		t.Fatal(err)
	}
	until(t, func() bool { return w.care.Many().Stage == albumcare.StagePlanned })

	timed(t, w.server, "/durchgang")
	start := time.Now()
	_, body := get(t, w.server, "/durchgang", "de")
	took := time.Since(start)
	buttons := strings.Count(body, "data-play=")
	if got := len(w.care.Many().Pairs); got != pairs || buttons != 2*onPage*titles {
		t.Errorf("%d pairs, %d buttons on the page", got, buttons)
	}
	t.Logf("%d pairs, %d buttons, %d bytes, %v", pairs, buttons, len(body), took)
}

// Started anew while the player still asks why the file failed, the late answer
// does not stop it.
func TestStartedTwiceInBrowser(t *testing.T) {
	demand(t)
	server, _, _ := chapterSite(t)
	b := openChrome(t)
	b.call("Page.enable", nil)
	const slow = `{ const f = window.fetch; window.fetch = async (url, how) => { if (how?.method === "HEAD") await new Promise((r) => setTimeout(r, 700)); return f(url, how) } }`
	b.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": noCodec + slow})
	b.visit(server, "/hoerbuecher/Novels/buch/Ann/Fog")
	b.press("[data-load]")
	b.press("[data-sounds] [data-queue]")
	b.eval(`new Promise((r) => setTimeout(r, 300))`)
	b.press("[data-sounds] [data-queue]")
	b.plays()
	b.wait(`document.querySelector("#player [data-status]").textContent === ""`)
	b.noErrors()
}
