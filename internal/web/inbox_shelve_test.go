package web_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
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

	status, where := postLocation(t, server, manyMove, url.Values{"pick": both, "lane": {"bootleg"}, "confirm": {"1"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=0&uebersprungen=2" {
		t.Errorf("move to its own lane: %d to %q, want 303 to 0 taken, 2 skipped", status, where)
	}

	status, where = postLocation(t, server, manyMove, url.Values{"pick": {both[0], pickOf("0", "bootleg/Nope")}, "lane": {"preview"}, "confirm": {"1"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=1&uebersprungen=1" {
		t.Errorf("move: %d to %q, want 303 to 1 taken, 1 skipped", status, where)
	}
	if _, body := get(t, server, where, "de"); !strings.Contains(body, "1 Aufträge angenommen, 1 übersprungen.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	waitGone(t, server, `value="0:bootleg/Live"`)

	status, where = postLocation(t, server, manyTrash, url.Values{"pick": {both[1]}, "confirm": {"1"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=1&uebersprungen=0" {
		t.Errorf("trash: %d to %q, want 303 to 1 taken, 0 skipped", status, where)
	}
	waitGone(t, server, `value="0:bootleg/Many"`)
}

// A folder an older Kontor stored and left in the inbox has its check box
// too.
func TestInboxShelveStoredRow(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "bootleg/Live", ".flac", 1)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	watching(t, in)

	old := model.Step{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "bootleg/Live/track 1.flac"},
		To: model.Place{Root: model.RootLibrary, Rel: "A/Live/01.flac"}}
	if _, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeImport, State: model.StateApplied, Folder: "A/Live", Steps: []model.Step{old}}); err != nil {
		t.Fatal(err)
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
	form := url.Values{"pick": {pickOf("0", "bootleg/Live")}, "lane": {"preview"}, "confirm": {"1"}}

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

// postBody posts a form from the same site and returns the status and the
// body of the answer, in German.
func postBody(t *testing.T, server *httptest.Server, path string, form url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Accept-Language", "de")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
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

// Without confirm a request only shows what it would do: source and target
// of each folder, what is skipped and why, the way back, and a form that
// sends the same choice with confirm. Nothing is queued.
func TestInboxShelveConfirm(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	form := url.Values{"pick": {pickOf("0", "bootleg/Live"), pickOf("0", "bootleg/Many"), pickOf("0", "bootleg/Nope")}, "lane": {"preview"}}

	res, body := postBody(t, server, manyMove, form)
	for _, want := range []string{"2 Ordner verschieben?", "Eingang/bootleg/Live → Eingang/<ins>preview/Live</ins>", "Eingang/<ins>preview/Many</ins>", "Bleiben liegen: 1", "<code>Eingang/bootleg/Nope</code>", ">unbekannt<", "kann im Hintergrund noch scheitern", "unter „Verlauf“ zurücknehmen", ">Ja, verschieben<", `name="confirm" value="1"`, `name="lane" value="preview"`, `name="pick" value="0:bootleg/Live"`, `href="/eingang"`, ">Abbrechen<"} {
		if res != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("move without confirm: %d, %q missing:\n%s", res, want, body)
		}
	}

	res, body = postBody(t, server, manyTrash, form)
	for _, want := range []string{"2 Ordner in den Papierkorb legen?", "Eingang/bootleg/Live → <ins>Papierkorb</ins>", ">Ja, in den Papierkorb<", `action="` + manyTrash + `"`} {
		if res != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("trash without confirm: %d, %q missing:\n%s", res, want, body)
		}
	}

	// Nothing was queued: both folders are still listed after a while.
	time.Sleep(200 * time.Millisecond)
	if _, page := get(t, server, "/eingang", "de"); !strings.Contains(page, `value="0:bootleg/Live"`) || !strings.Contains(page, `value="0:bootleg/Many"`) {
		t.Errorf("a folder left without the owner's yes:\n%s", page)
	}

	form.Set("confirm", "1")
	if status, where := postLocation(t, server, manyMove, form); status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=1" {
		t.Errorf("move with confirm: %d to %q, want 303 to 2 taken, 1 skipped", status, where)
	}
	_, body = get(t, server, "/eingang", "en")
	if strings.Contains(body, "Ja, verschieben") {
		t.Error("the page of the inbox holds the question")
	}
}

// The page asks in English too, and refuses with the read-only switch on
// and from another site.
func TestInboxShelveConfirmRefusals(t *testing.T) {
	server, in := inboxWith(t)
	form := url.Values{"pick": {pickOf("0", "bootleg/Live")}, "lane": {"preview"}}
	for _, path := range []string{manyMove, manyTrash} {
		if got := post(t, server, path, form, "same-origin"); got != http.StatusConflict {
			t.Errorf("%s asked with the read-only switch on: %d, want 409", path, got)
		}
	}

	watching(t, in)
	for _, path := range []string{manyMove, manyTrash} {
		if got := post(t, server, path, form, "cross-site"); got != http.StatusForbidden {
			t.Errorf("%s asked from another site: %d, want 403", path, got)
		}
	}
	form.Set("lane", "nope")
	if got := post(t, server, manyMove, form, "same-origin"); got != http.StatusBadRequest {
		t.Errorf("asked about the lane nope: %d, want 400", got)
	}
}
