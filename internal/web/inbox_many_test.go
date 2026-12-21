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
	for _, want := range []string{`id="many"`, ">Vorschau für gewählte<", ">Gewählte einlagern<", `formaction="` + manyStore + `"`, `action="` + manyPreview + `"`, `name="folder" value="bootleg/Live" form="many"`, `name="folder" value="bootleg/Many" form="many"`} {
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

// Many folders are previewed and stored in one request each; the page
// says how many were taken and skipped.
func TestInboxManyAsk(t *testing.T) {
	server, in := inboxWith(t)
	watching(t, in)
	both := url.Values{"folder": {"bootleg/Live", "bootleg/Many"}}

	status, where := postLocation(t, server, manyPreview, both)
	if status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=0" {
		t.Fatalf("preview of many: %d to %q, want 303 to the counts", status, where)
	}
	if _, body := get(t, server, where, "de"); !strings.Contains(body, "2 Aufträge angenommen, 0 übersprungen.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	for deadline := time.Now().Add(pageWait); ; time.Sleep(10 * time.Millisecond) {
		_, body := get(t, server, "/eingang", "de")
		if strings.Count(body, storeForm) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for both previews:\n%s", body)
		}
	}

	// A folder that is not there is skipped.
	both.Add("folder", "bootleg/Nope")
	status, where = postLocation(t, server, manyStore, both)
	if status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=1" {
		t.Fatalf("store of many: %d to %q, want 303 to the counts", status, where)
	}
	if _, body := get(t, server, where, "en"); !strings.Contains(body, "2 requests taken, 1 skipped.") {
		t.Errorf("no note on the page:\n%s", body)
	}
	pageHas(t, server, ">eingelagert<")
}

// Many are refused with no folder chosen, from another site, and with the
// read-only switch on.
func TestInboxManyRefusals(t *testing.T) {
	server, in := inboxWith(t)
	form := url.Values{"folder": {"bootleg/Live"}}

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
