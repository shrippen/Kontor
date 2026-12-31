package web_test

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Each page with a foot offers the look, hidden until its script can set it.
func TestLookSwitch(t *testing.T) {
	server := site(t)
	for _, path := range []string{"/", "/ueber"} {
		holds(t, server, path, `<span data-looks hidden>`, `role="group" aria-label="Aussehen"`,
			`data-look="">Wie das Gerät</button>`, `data-look="light">Hell</button>`, `data-look="dark">Dunkel</button>`)
	}
	_, body := get(t, server, "/", "en")
	for _, want := range []string{`aria-label="Appearance"`, ">As the device</button>", ">Light</button>", ">Dark</button>"} {
		if !strings.Contains(body, want) {
			t.Errorf("/ in English lacks %q", want)
		}
	}
}

const (
	lookNow     = `document.documentElement.dataset.theme`
	lookPressed = `document.querySelector("[data-look][aria-pressed=true]")?.dataset.look`
	lookShown   = `document.querySelector("[data-looks]")?.offsetParent !== null`
)

// deviceLooks has the browser say that the device is light or dark.
func (b *chromeTab) deviceLooks(scheme string) {
	b.call("Emulation.setEmulatedMedia", map[string]any{"features": []any{map[string]any{"name": "prefers-color-scheme", "value": scheme}}})
}

// looks waits for the look of the page and the button pressed, "" the device's.
func (b *chromeTab) looks(theme, choice string) {
	b.t.Helper()
	b.wait(lookShown + ` && ` + lookNow + ` === "` + theme + `" && ` + lookPressed + ` === "` + choice + `"`)
}

// reloads loads the page anew and waits for it.
func (b *chromeTab) reloads(server *httptest.Server, path string) {
	b.t.Helper()
	b.eval(`window.stale = true`)
	b.visit(server, path)
	b.wait(`!window.stale && document.readyState === "complete"`)
}

// The choice outlives a load and holds on the pages without a switch; as the
// device the page follows it at once.
func TestLookInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := openChrome(t)
	b.deviceLooks("light")
	b.visit(server, "/ueber")
	b.looks("light", "")
	b.deviceLooks("dark")
	b.looks("dark", "")

	b.press(`[data-look=light]`)
	b.looks("light", "light")
	b.deviceLooks("light")
	b.deviceLooks("dark")
	b.looks("light", "light")
	b.reloads(server, "/ueber")
	b.looks("light", "light")

	for _, path := range []string{"/anmelden", "/none"} {
		b.reloads(server, path)
		b.wait(lookNow + ` === "light"`)
	}

	b.reloads(server, "/ueber")
	b.press(`[data-look=dark]`)
	b.deviceLooks("light")
	b.looks("dark", "dark")

	b.press(`[data-look='']`)
	b.looks("light", "")
	b.deviceLooks("dark")
	b.looks("dark", "")

	// What another version may have kept counts as nothing.
	b.eval(`localStorage.setItem("kontor.theme", "blue")`)
	b.reloads(server, "/ueber")
	b.looks("dark", "")
	b.noErrors()
}

// A page swapped in below the player keeps the look and the switch.
func TestLookAfterSwapInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := openChrome(t)
	b.deviceLooks("dark")
	b.visit(server, "/ueber")
	b.wait(`document.readyState === "complete"`)
	b.press(`[data-look=light]`)
	b.eval(`window.kept = true; window.kontorShow(document.documentElement.outerHTML, new URL(location.href), () => {})`)
	b.looks("light", "light")
	b.eval(`document.getElementById("player").hidden = false; document.querySelector("nav a[href='/bibliothek']").click()`)
	b.wait(`location.pathname === "/bibliothek" && document.querySelector("main input[type=search]")`)
	b.looks("light", "light")
	if b.eval(`window.kept`) != true {
		t.Error("loaded anew, not swapped")
	}
	b.noErrors()
}
