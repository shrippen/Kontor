package web_test

import "testing"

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
