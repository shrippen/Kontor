package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	manyMove  = "/eingang/verschieben-alle"
	manyTrash = "/eingang/loeschen-alle"
)

// The form of many offers the lane to move to, with the buttons to move
// and to trash, in both languages; none with the read-only switch on.
func TestInboxShelveButtons(t *testing.T) {
	server, in := inboxWith(t)

	_, body := get(t, server, "/eingang", "de")
	if strings.Contains(body, manyMove) || strings.Contains(body, manyTrash) {
		t.Errorf("buttons while the read-only switch is on:\n%s", body)
	}

	watching(t, in)
	_, body = get(t, server, "/eingang", "de")
	for _, want := range []string{`name="lane"`, `<option value="auto">`, `<option value="preview">`, `<option value="bootleg">`, `formaction="` + manyMove + `"`, `formaction="` + manyTrash + `"`, ">Verschieben<", ">In den Papierkorb<", ">Zielspur<"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
	_, body = get(t, server, "/eingang", "en")
	for _, want := range []string{">Move<", ">To the trash<", ">Target lane<"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing in English:\n%s", want, body)
		}
	}
}

// A request to move or trash answers with the counts; a folder in the
// lane already, or not there, is skipped. The moved folder leaves the
// page at once.
func TestInboxShelveAsk(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	both := []string{pickOf("0", "bootleg/Live"), pickOf("0", "bootleg/Many")}

	status, where := postLocation(t, server, manyMove, url.Values{"pick": both, "lane": {"bootleg"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=0&uebersprungen=2" {
		t.Errorf("move to its own lane: %d to %q, want 303 to 0 taken, 2 skipped", status, where)
	}

	status, where = postLocation(t, server, manyMove, url.Values{"pick": {both[0], pickOf("0", "bootleg/Nope")}, "lane": {"preview"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=1&uebersprungen=1" {
		t.Errorf("move: %d to %q, want 303 to 1 taken, 1 skipped", status, where)
	}
	if _, body := get(t, server, where, "de"); !strings.Contains(body, "1 Aufträge angenommen, 1 übersprungen.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	waitGone(t, server, `value="0:bootleg/Live"`)

	status, where = postLocation(t, server, manyTrash, url.Values{"pick": {both[1]}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=1&uebersprungen=0" {
		t.Errorf("trash: %d to %q, want 303 to 1 taken, 0 skipped", status, where)
	}
	waitGone(t, server, `value="0:bootleg/Many"`)
}

// A stored folder has its check box too.
func TestInboxShelveStoredRow(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	picks := shownPicks(t, server, 1)
	if status, _ := postLocation(t, server, manyStore, url.Values{"pick": picks}); status != http.StatusSeeOther {
		t.Fatalf("store: %d, want 303", status)
	}

	body := pageHas(t, server, ">eingelagert<")
	if !strings.Contains(body, `name="pick" value="0:bootleg/Live" form="many"`) {
		t.Errorf("no check box on the stored row:\n%s", body)
	}
}

// Both requests are refused with no folder, an unknown lane, from another
// site, and with the read-only switch on.
func TestInboxShelveRefusals(t *testing.T) {
	server, in := inboxWith(t)
	form := url.Values{"pick": {pickOf("0", "bootleg/Live")}, "lane": {"preview"}}

	for _, path := range []string{manyMove, manyTrash} {
		if got := post(t, server, path, form, "same-origin"); got != http.StatusConflict {
			t.Errorf("%s with the read-only switch on: %d, want 409", path, got)
		}
	}

	watching(t, in)
	for _, path := range []string{manyMove, manyTrash} {
		if got := post(t, server, path, url.Values{"lane": {"preview"}}, "same-origin"); got != http.StatusBadRequest {
			t.Errorf("%s with no folder: %d, want 400", path, got)
		}
		if got := post(t, server, path, form, "cross-site"); got != http.StatusForbidden {
			t.Errorf("%s from another site: %d, want 403", path, got)
		}
	}
	for _, lane := range []string{"nope", "", "../library"} {
		form.Set("lane", lane)
		if got := post(t, server, manyMove, form, "same-origin"); got != http.StatusBadRequest {
			t.Errorf("move to the lane %q: %d, want 400", lane, got)
		}
	}
}

// waitGone polls the inbox page until it no longer holds text.
func waitGone(t *testing.T, server *httptest.Server, text string) {
	t.Helper()
	var body string
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, "/eingang", "de"); !strings.Contains(body, text) {
			return
		}
	}
	t.Fatalf("timed out waiting for %q to leave the page:\n%s", text, body)
}
