package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// pickOf is the value of a check box: the preview the row shows, 0 if none, and the folder.
func pickOf(id, folder string) string { return id + ":" + folder }

const (
	manyPreview = "/eingang/vorschau-alle"
	manyStore   = "/eingang/einlagern-alle"
)

// postLocation is post, returning where the answer redirects to.
func postLocation(t *testing.T, server *httptest.Server, path string, form url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}

// Each askable row has a check box for the form of many; none with the
// read-only switch on, and then no buttons either.
func TestInboxManyBoxes(t *testing.T) {
	server, in := inboxWith(t)

	_, body := get(t, server, "/eingang", "de")
	if strings.Contains(body, `form="many"`) || strings.Contains(body, `id="many"`) {
		t.Errorf("a check box or the form of many while the read-only switch is on:\n%s", body)
	}

	watching(t, in)
	_, body = get(t, server, "/eingang", "de")
	for _, want := range []string{`id="many"`, ">Vorschau für gewählte<", `<p class="sub">Ordner mit einer aktuellen Vorschau werden übersprungen.</p>`, ">Gewählte einlagern<", `formaction="` + manyStore + `"`, `action="` + manyPreview + `"`, `name="pick" value="0:bootleg/Live" form="many"`, `name="pick" value="0:bootleg/Many" form="many"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, body)
		}
	}
	if n := strings.Count(body, `form="many"`); n != 2 {
		t.Errorf("%d check boxes, want 2:\n%s", n, body)
	}
	_, body = get(t, server, "/eingang", "en")
	for _, want := range []string{">Preview chosen<", ">Store chosen<"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing in English:\n%s", want, body)
		}
	}
}

// pickField finds each check box's value: the preview its row shows and the folder.
var pickField = regexp.MustCompile(`name="pick" value="([1-9]\d*:[^"]+)" form="many"`)

// shownPicks waits until n rows show a preview and returns their check box values.
func shownPicks(t *testing.T, server *httptest.Server, n int) []string {
	t.Helper()
	var body string
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		_, body = get(t, server, "/eingang", "de")
		found := pickField.FindAllStringSubmatch(body, -1)
		if len(found) != n || strings.Contains(body, "Vorschau wird berechnet") {
			continue
		}
		var out []string
		for _, f := range found {
			out = append(out, f[1])
		}
		return out
	}
	t.Fatalf("timed out waiting for %d previews on the page:\n%s", n, body)
	return nil
}

// Many folders are previewed and stored in one request each; the page
// says how many were taken and skipped.
func TestInboxManyAsk(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	both := url.Values{"pick": {pickOf("0", "bootleg/Live"), pickOf("0", "bootleg/Many")}}

	status, where := postLocation(t, server, manyPreview, both)
	if status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=0" {
		t.Fatalf("preview of many: %d to %q, want 303 to the counts", status, where)
	}
	if _, body := get(t, server, where, "de"); !strings.Contains(body, "2 Aufträge angenommen, 0 übersprungen.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	picks := shownPicks(t, server, 2)
	// By folder: "Live" is stored first, whichever the page lists first.
	slices.SortFunc(picks, func(a, b string) int {
		_, one, _ := strings.Cut(a, ":")
		_, two, _ := strings.Cut(b, ":")
		return strings.Compare(one, two)
	})

	// A folder that is not there is skipped.
	both = url.Values{"pick": append(picks, pickOf("1", "bootleg/Nope"))}
	status, where = postLocation(t, server, manyStore, both)
	if status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=1" {
		t.Fatalf("store of many: %d to %q, want 303 to the counts", status, where)
	}
	if _, body := get(t, server, where, "en"); !strings.Contains(body, "2 requests taken, 1 skipped.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	// Imported, the first folder leaves the inbox; the second wants the
	// same library folder and waits.
	waitGone(t, server, ":bootleg/Live\"")
}

// Many are refused with no folder chosen, from another site, and with the
// read-only switch on.
func TestInboxManyRefusals(t *testing.T) {
	server, in := inboxWith(t)
	form := url.Values{"pick": {pickOf("0", "bootleg/Live")}}

	for _, path := range []string{manyPreview, manyStore} {
		if got := post(t, server, path, form, "same-origin"); got != http.StatusConflict {
			t.Errorf("%s with the read-only switch on: %d, want 409", path, got)
		}
	}

	watching(t, in)
	for _, path := range []string{manyPreview, manyStore} {
		if got := post(t, server, path, url.Values{}, "same-origin"); got != http.StatusBadRequest {
			t.Errorf("%s with no folder: %d, want 400", path, got)
		}
		if got := post(t, server, path, form, "cross-site"); got != http.StatusForbidden {
			t.Errorf("%s from another site: %d, want 403", path, got)
		}
	}
}

// Only a preview the page showed is stored: a row that showed none sends
// 0, and a preview since replaced by another is refused. Nothing is
// imported.
func TestInboxManyUnseen(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, storeForm) {
		t.Fatalf("a preview before any was asked for:\n%s", body)
	}

	// The page showed no preview, one is made meanwhile.
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	first := shownPicks(t, server, 1)[0]

	status, where := postLocation(t, server, manyStore, url.Values{"pick": {pickOf("0", "bootleg/Live"), "x:bootleg/Live", "bootleg/Live"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=0&uebersprungen=3" {
		t.Errorf("store of an unseen preview: %d to %q, want 303 to 0 taken, 3 skipped", status, where)
	}

	// The seen preview is replaced by a newer one.
	if got := post(t, server, "/eingang/vorschau", url.Values{"folder": {"bootleg/Live"}}, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("second preview: %d, want 303", got)
	}
	for deadline := time.Now().Add(pageWait); shownPicks(t, server, 1)[0] == first; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the second preview")
		}
	}
	status, where = postLocation(t, server, manyStore, url.Values{"pick": {first}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=0&uebersprungen=1" {
		t.Errorf("store of a replaced preview: %d to %q, want 303 to 0 taken, 1 skipped", status, where)
	}
	if _, body := get(t, server, "/verlauf", "de"); !strings.Contains(body, "Noch keine Änderung") {
		t.Errorf("an import of a preview the page did not show:\n%s", body)
	}
}

// Choosing every folder of a large inbox fits the form: 300 long names.
func TestInboxManyLarge(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	var picks []string
	for i := range 300 {
		picks = append(picks, pickOf("0", fmt.Sprintf("preview/Künstler Name – Ein Albumtitel (2019) [FLAC] %03d", i)))
	}
	for _, path := range []string{manyPreview, manyStore} {
		status, where := postLocation(t, server, path, url.Values{"pick": picks})
		if status != http.StatusSeeOther || where != "/eingang?angenommen=0&uebersprungen=300" {
			t.Errorf("%s with 300 folders: %d to %q, want 303 to 0 taken, 300 skipped", path, status, where)
		}
	}
}
