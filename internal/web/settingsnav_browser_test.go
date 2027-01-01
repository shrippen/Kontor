package web_test

import "testing"

// Between 1010 and 1100px the header has two lines; what stays while the page
// rolls, as the list of the settings, must not end up below it.
func TestSettingsNavBelowHeader(t *testing.T) {
	demand(t)
	s := newSetupBench(t, folderLines+shelfLines)
	b := signedIn(t, s.server, "/einstellungen/pfade")
	b.window(1050, 500)
	b.wait(`document.readyState === "complete"`)
	b.eval(`scrollTo({top: 400, behavior: "instant"})`)

	for _, part := range []string{".settings-nav", ".pb-preview"} {
		if at := b.eval(`getComputedStyle(document.querySelector("` + part + `")).position`); at != "sticky" {
			t.Errorf("%s is %v", part, at)
		}
		gap := b.eval(`parseFloat(getComputedStyle(document.querySelector("` + part + `")).top) - document.querySelector(".nav").getBoundingClientRect().bottom`)
		if px, ok := gap.(float64); !ok || px < 0 {
			t.Errorf("%s stays %v px below the header's end", part, gap)
		}
	}
	b.noErrors()
}
