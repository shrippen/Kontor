package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const splitPath = "/eingang/teilen"

// mixedPage serves an inbox with a folder of two albums and one of one.
func mixedPage(t *testing.T) (*httptest.Server, *inbox.Service) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Mix", Albums: []model.Group{
			{Name: "Fog", Tracks: 2, Files: model.JoinNames([]string{"01.flac", "02.flac"}), Stays: "cover.jpg"},
			{Name: "Sea", Tracks: 3, Files: "03.flac"}}},
		{Folder: "preview/One", Albums: []model.Group{{Name: "One", Tracks: 4}}},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}

	// Just written, so no pass searches them and the rows above stay.
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/Mix", ".flac", 2)
	testkit.Album(t, folders, "preview/One", ".flac", 1)
	return serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
}

// A folder of several albums has the button to split it, only while writing
// is allowed; the button asks first, and only the confirmed form queues.
func TestInboxSplit(t *testing.T) {
	server, in := mixedPage(t)
	form := url.Values{"folder": {"preview/Mix"}}
	button := `action="` + splitPath + `"`

	if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, button) {
		t.Errorf("button while read-only:\n%s", body)
	}
	if got := post(t, server, splitPath, form, "same-origin"); got != http.StatusConflict {
		t.Errorf("read-only: %d, want 409", got)
	}

	watching(t, in)
	_, body := get(t, server, "/eingang", "de")
	if strings.Count(body, button) != 1 || !strings.Contains(body, ">Teilen<") || !strings.Contains(body, "Fog (2 Titel), Sea (3 Titel)</p>") {
		t.Errorf("no single button:\n%s", body)
	}
	for _, path := range []url.Values{form, {"folder": {"preview/Mix"}, "confirm": {"1"}}} {
		if got := post(t, server, splitPath, path, "cross-site"); got != http.StatusForbidden {
			t.Errorf("from another site: %d, want 403", got)
		}
	}
	if got := post(t, server, splitPath, url.Values{"folder": {"preview/One"}}, "same-origin"); got != http.StatusConflict {
		t.Errorf("one album: %d, want 409", got)
	}

	checkQuestion(t, server, form)
	form.Set("confirm", "1")
	if got := post(t, server, splitPath, form, "same-origin"); got != http.StatusConflict {
		t.Errorf("without what was shown: %d, want 409", got)
	}
	_, body = postBody(t, server, splitPath, url.Values{"folder": {"preview/Mix"}})
	_, seen, _ := strings.Cut(body, `name="seen" value="`)
	seen, _, _ = strings.Cut(seen, `"`)
	form.Set("seen", seen)
	if status, where := postLocation(t, server, splitPath, form); status != http.StatusSeeOther || where != "/eingang" {
		t.Errorf("confirmed: %d to %q", status, where)
	}
}

// checkQuestion checks the page that asks before the split.
func checkQuestion(t *testing.T, server *httptest.Server, form url.Values) {
	t.Helper()
	status, body := postBody(t, server, splitPath, form)
	for _, want := range []string{"„Mix“ in 2 Ordner teilen?", "<strong>Fog</strong>", "2 Titel", "Eingang/preview/Mix → Eingang/preview/<ins>Mix - Sea</ins>", "Bleibt im alten Ordner: <code>cover.jpg</code>", ">Ja, teilen<", `name="confirm" value="1"`, `name="folder" value="preview/Mix"`} {
		if status != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%d, %q missing:\n%s", status, want, body)
		}
	}
}
