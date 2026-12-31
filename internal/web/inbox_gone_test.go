package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	liveStore = liveRow + `.querySelector('form[action="` + storePath + `"]')`
	liveAlbum = liveRow + `.querySelector('a[href^="/album/"]')`
	liveStays = liveRow + `.closest("#deins") && ` + liveRow + `.textContent.includes("`
)

// goneInbox is inboxWith, written to, with the folders and a way to look
// through them again.
func goneInbox(t *testing.T) (server *httptest.Server, folders files.Folders, look func()) {
	t.Helper()
	d := testkit.Database(t)
	folders = testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 2)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveInbox(t, d, lib, folders, sungLyrics{}.songs)
	look = func() {
		if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		searchedNow(t, d)
	}
	look()
	watching(t, in)
	return server, folders, look
}

// storedBefore takes bootleg/Live into the library and brings another album in
// under the same name.
func storedBefore(t *testing.T) (*httptest.Server, string, func()) {
	t.Helper()
	server, folders, look := goneInbox(t)
	dir := folders[model.RootInbox]
	if got := post(t, server, previewPath, url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	id := regexp.MustCompile(`name="change" value="(\d+)"`).FindStringSubmatch(pageHas(t, server, storeForm))[1]
	if got := post(t, server, storePath, url.Values{"folder": {"bootleg/Live"}, "change": {id}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("store: %d", got)
	}
	offList(t, server)
	newAlbum(t, dir)
	look()
	return server, dir, look
}

// offList waits until bootleg/Live is stored: the search is forgotten last.
func offList(t *testing.T, server *httptest.Server) {
	t.Helper()
	for end := time.Now().Add(browserWait); ; time.Sleep(50 * time.Millisecond) {
		if _, page := get(t, server, "/eingang", "de"); !strings.Contains(page, `data-row="bootleg/Live"`) {
			return
		}
		if time.Now().After(end) {
			t.Fatal("not stored")
		}
	}
}

// The held row of a stored album names it and shows its cover, no longer the
// bare folder.
func TestInboxHeldNamesAlbum(t *testing.T) {
	server, _, _ := goneInbox(t)
	if got := post(t, server, previewPath, url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d", got)
	}
	id := regexp.MustCompile(`name="change" value="(\d+)"`).FindStringSubmatch(pageHas(t, server, storeForm))[1]
	if got := post(t, server, storePath, url.Values{"folder": {"bootleg/Live"}, "change": {id}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("store: %d", got)
	}
	offList(t, server)

	_, page := get(t, server, "/eingang?halten="+url.QueryEscape("deins@1@"+id+":bootleg/Live"), "de")
	row := regexp.MustCompile(`(?s)data-row="bootleg/Live".*?</span></div>`).FindString(page)
	if !regexp.MustCompile(`class="meta">[^<]+ – [^<]+ · `).MatchString(row) {
		t.Errorf("album not named: %s", row)
	}
}

// newAlbum brings another album in as bootleg/Live.
func newAlbum(t *testing.T, dir string) {
	t.Helper()
	for i := 1; i <= 3; i++ {
		testkit.Audio(t, filepath.Join(dir, "bootleg/Live", fmt.Sprintf("%d.flac", i)), model.Tags{
			model.TagAlbum: {"new album"}, model.TagAlbumArtist: {"New Artist"}, model.TagArtist: {"New Artist"},
			model.TagTitle: {fmt.Sprintf("new title %d", i)}, model.TagTrack: {strconv.Itoa(i)},
		})
	}
}

// A held folder that was not stored says what became of it, and leads to no
// album, though an earlier folder of its name was stored.
func TestInboxHeldGone(t *testing.T) {
	demand(t)
	for _, c := range []struct {
		name, says string
		take       func(t *testing.T, b *chromeTab, server *httptest.Server, dir string, look func())
	}{
		{"trash", "in den Papierkorb gelegt", func(t *testing.T, b *chromeTab, server *httptest.Server, _ string, _ func()) {
			shelved(t, b, server, manyTrash, "")
		}},
		{"moved", "liegt nicht mehr im Eingang", func(t *testing.T, b *chromeTab, server *httptest.Server, _ string, _ func()) {
			shelved(t, b, server, manyMove, "preview")
		}},
		{"removed", "liegt nicht mehr im Eingang", func(t *testing.T, _ *chromeTab, _ *httptest.Server, dir string, look func()) {
			if err := os.RemoveAll(filepath.Join(dir, "bootleg/Live")); err != nil {
				t.Fatal(err)
			}
			look()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			server, dir, look := storedBefore(t)
			b := signedIn(t, server, "/eingang")
			heldAsking(b, liveRow, "[data-preview]")
			b.wait(liveRow + `?.dataset.doing === "planned"`)

			c.take(t, b, server, dir, look)

			b.wait(liveStays + c.says + `")`)
			b.wait(`!` + liveAlbum + ` && !` + liveRow + `.textContent.includes("eingelagert") && window.loadedOnce`)
			b.noErrors()
		})
	}
}

// shelved moves or trashes bootleg/Live from elsewhere.
func shelved(t *testing.T, b *chromeTab, server *httptest.Server, path, lane string) {
	t.Helper()
	pick, _ := b.eval(liveRow + `.querySelector("input[name=pick]").value`).(string)
	form := url.Values{"pick": {pick}, "confirm": {"1"}, "lane": {lane}}
	if got := post(t, server, path, form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("%s: %d", path, got)
	}
}

// Stored and taken back, the folder is no longer said to be stored once it is
// removed.
func TestInboxHeldUndone(t *testing.T) {
	demand(t)
	server, folders, look := goneInbox(t)
	dir := folders[model.RootInbox]
	b := signedIn(t, server, "/eingang")
	heldAsking(b, liveRow, "[data-preview]")
	b.wait(liveStore)
	id, _ := b.eval(liveStore + `.querySelector("input[name=change]").value`).(string)
	b.eval(liveStore + `.querySelector("button").click()`)
	b.wait(liveAlbum)

	if got := post(t, server, "/verlauf/"+id+"/zuruecknehmen", url.Values{"confirm": {"1"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("undo: %d", got)
	}
	track := filepath.Join(dir, "bootleg/Live/track 1.flac")
	for end := time.Now().Add(browserWait); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(track); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not taken back")
		}
	}
	look()
	b.wait(`!` + liveAlbum + ` && ` + liveRow + `.querySelector("[data-preview]")`)
	if err := os.RemoveAll(filepath.Join(dir, "bootleg/Live")); err != nil {
		t.Fatal(err)
	}
	look()

	b.wait(liveStays + `liegt nicht mehr im Eingang")`)
	b.wait(`!` + liveAlbum + ` && window.loadedOnce`)
	b.noErrors()
}

// The next sending takes away what was said of a refused one.
func TestInboxRowSorryGone(t *testing.T) {
	demand(t)
	server, in := inboxWith(t)
	watching(t, in)
	release := refuseFirst(t, server, previewPath)
	b := signedIn(t, server, "/eingang")

	heldAsking(b, liveRow, "[data-preview]")
	release()
	b.wait(sorryText + `.includes("Abgelehnt im Test")`)
	b.eval(liveRow + `.querySelector("[data-preview]").click()`)
	b.wait(liveStore)
	b.wait(`!document.querySelector("[data-sorry]") && window.loadedOnce`)
	b.noErrors()
}

// Another album under the name of a stored one is not said to be stored once
// it is gone.
func TestInboxHeldNameAgain(t *testing.T) {
	demand(t)
	server, folders, look := goneInbox(t)
	dir := folders[model.RootInbox]
	b := signedIn(t, server, "/eingang")
	heldAsking(b, liveRow, "[data-preview]")
	b.wait(liveStore)
	b.eval(liveStore + `.querySelector("button").click()`)
	b.wait(liveAlbum) // stored as before

	newAlbum(t, dir)
	look()
	b.wait(`!` + liveAlbum + ` && ` + liveRow + `.querySelector("[data-preview]")`)
	if err := os.RemoveAll(filepath.Join(dir, "bootleg/Live")); err != nil {
		t.Fatal(err)
	}
	look()

	b.wait(liveStays + `liegt nicht mehr im Eingang")`)
	b.wait(`!` + liveAlbum + ` && window.loadedOnce`)
	b.noErrors()
}

// So it is where the tab was hidden while the first was stored and the other
// came: it never saw the first gone.
func TestInboxHeldNameUnseen(t *testing.T) {
	demand(t)
	server, folders, look := goneInbox(t)
	dir := folders[model.RootInbox]
	b := signedIn(t, server, "/eingang")
	heldAsking(b, liveRow, "[data-preview]")
	b.wait(liveStore)
	b.eval(`window.asleep = true; Object.defineProperty(document, "hidden", { configurable: true, get: () => window.asleep })`)
	b.eval(liveStore + `.querySelector("button").click()`)
	offList(t, server)
	time.Sleep(1100 * time.Millisecond) // when a change ended is known to the second

	newAlbum(t, dir)
	look()
	b.eval(`window.asleep = false; document.dispatchEvent(new Event("visibilitychange"))`)
	b.wait(liveRow + `.dataset.change === "0"`) // the other has no preview yet
	if err := os.RemoveAll(filepath.Join(dir, "bootleg/Live")); err != nil {
		t.Fatal(err)
	}
	look()

	b.wait(liveStays + `liegt nicht mehr im Eingang")`)
	b.wait(`!` + liveAlbum + ` && window.loadedOnce`)
	b.noErrors()
}
