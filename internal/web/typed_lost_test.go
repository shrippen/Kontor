package web_test

import (
	"net/http"
	"testing"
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
