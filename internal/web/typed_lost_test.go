package web_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The button that starts picking, clicked right after typing, comes back to
// the text typed.
func TestTypingThenStartPick(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 8)
	asked, _ := holdFirst(t, server, searchFor("alpha"))
	b := signedIn(t, server, "/bibliothek")
	b.focusSearch()

	b.typeText("alpha")
	awaited(t, asked)
	b.eval(`window.old = true; document.querySelector("[data-part=head] a").click()`)
	b.wait(`!window.old && ` + searchBox + `?.value === "alpha" && ` + foundNow + ` === "4 Alben"`)
	b.wait(`new URLSearchParams(location.search).get("auswahl") === "1"`)
	b.noErrors()
}

// A filter clicked before the answer takes the text along too.
func TestTypingThenFilter(t *testing.T) {
	demand(t)
	server, _ := wallSite(t, 8)
	asked, _ := holdFirst(t, server, searchFor("alpha"))
	b := signedIn(t, server, "/bibliothek")
	b.focusSearch()

	b.typeText("alpha")
	awaited(t, asked)
	b.eval(`window.old = true; document.querySelector("#filter a").click()`)
	b.wait(`!window.old && ` + searchBox + `?.value === "alpha" && [...new URLSearchParams(location.search).keys()].length > 1`)
	b.noErrors()
}

// What is typed before the script of a swapped in page has come is searched.
func TestTypingBeforeScript(t *testing.T) {
	demand(t)
	server, _, _ := soundSite(t)
	asked, release := holdFirst(t, server, func(r *http.Request) bool { return r.URL.Path == "/static/typing.js" })
	b := signedIn(t, server, "/album/Cy/Tones%20&%20more")
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`document.querySelector("[data-queue]").click()`)
	b.plays()
	b.eval(`document.querySelector(".nav-links a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector(".cover-wall")`)
	awaited(t, asked)
	b.focusSearch()

	b.typeText("zzz")
	release()
	b.wait(foundNow + ` === "0 Alben" && new URLSearchParams(location.search).get("q") === "zzz"`)
	b.noErrors()
}

// After an upload what plays goes on: the answer is swapped in.
func TestUploadKeepsPlaying(t *testing.T) {
	demand(t)
	d, folders := testkit.Database(t), testkit.Folders(t)
	toneFile(t, filepath.Join(folders[model.RootLibrary], tonesFolder, plainTrack), "flac", "Plain", "1")
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, lib, folders, nil) // served: an upload is taken
	watching(t, in)
	until(t, queues[in].Serving)
	b := signedIn(t, server, "/album/Cy/Tones%20&%20more")
	b.wait(`document.querySelector("[data-queue]") && !document.querySelector("[data-queue]").hidden`)
	b.eval(`window.loadedOnce = true; document.querySelector("[data-queue]").click()`)
	b.plays()
	b.eval(`document.querySelector(".nav-links a[href='/eingang']").click()`)
	b.wait(`location.pathname === "/eingang" && document.querySelector("[data-upload]")`)

	b.eval(`const files = new DataTransfer(); files.items.add(new File(["x"], "a.txt"));
		const form = document.querySelector("[data-upload]");
		form.closest("details").open = true;
		form.querySelector("input[multiple]").files = files.files;`)
	// upload.js runs once the page is swapped in.
	b.wait(`[...document.querySelectorAll("script")].some((s) => s.src.includes("upload.js"))`)
	b.eval(`window.sent = document.querySelector("[data-upload]"); window.sent.requestSubmit()`)
	b.wait(`location.search.includes("hochgeladen=")`)
	b.wait(`document.querySelector("[data-upload]")`)
	if b.eval(`window.loadedOnce === true`) != true {
		t.Error("the page was loaded anew")
	}
	b.plays()
	b.noErrors()
}
