package web_test

import (
	"context"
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
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const enteredID = "cccccccc-0000-0000-0000-000000000001"

// entered is a MusicBrainz that has one release, whatever is asked.
type entered struct{}

func (entered) Search(context.Context, model.Query) ([]model.Candidate, error) {
	return []model.Candidate{{ReleaseID: enteredID, Title: "Known <Fog>", Artist: "Ann"}}, nil
}
func (e entered) ByAddress(ctx context.Context, _ string) ([]model.Candidate, error) {
	return e.Search(ctx, model.Query{})
}
func (e entered) ByBarcode(ctx context.Context, _ string) ([]model.Candidate, error) {
	return e.Search(ctx, model.Query{})
}

// From the inbox to MusicBrainz' form and back with the new ID (H-01, H-06
// to H-08): Kontor fills the form in, only the browser sends it.
func TestEntryPage(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "prepare/Fog", ".flac", 2)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "prepare/Fog", Searched: time.Now(), Tries: 1}); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	const page = "/eingang/eintragen?folder=prepare%2FFog"
	folder := url.Values{"folder": {"prepare/Fog"}}
	if code := post(t, server, "/eingang/eintragen", folder, "same-origin"); code != http.StatusConflict {
		t.Errorf("read-only: %d", code)
	}

	watching(t, in)
	if !strings.Contains(pageHas(t, server, "prepare"), `action="/eingang/eintragen"`) {
		t.Error("the inbox does not lead here")
	}
	if code, to := postLocation(t, server, "/eingang/eintragen", folder); code != http.StatusSeeOther || to != page {
		t.Fatalf("%d %q", code, to)
	}
	waits := func(want ...string) string {
		t.Helper()
		body := ""
		for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			_, body = get(t, server, page, "de")
			if !strings.Contains(body, `aria-live="polite">`) {
				break
			}
		}
		for _, part := range want {
			if !strings.Contains(body, part) {
				t.Errorf("no %q:\n%s", part, body)
			}
		}
		return body
	}
	waits("Known &lt;Fog&gt;", `name="0.1.titel"`, `action="https://musicbrainz.org/release/add" target="_blank"`,
		`name="redirect_uri" value="`+server.URL+`/eingang/eintragen?folder=prepare%2FFog"`)

	form := url.Values{"folder": {"prepare/Fog"}, "titel": {" Fog & Sea "}, "kuenstler": {"Ann"}, "art": {"Album"}, "zusatzart": {"Live", "nonsense"}, "barcode": {"4006381333931"},
		"0.titel": {""}, "0.format": {"CD"}, "0.0.nummer": {"1"}, "0.0.titel": {"Uno"}, "0.0.kuenstler": {"Ann"}, "0.1.nummer": {"2"}, "0.1.titel": {"Due"}, "0.1.kuenstler": {"Bo"}}
	if code := post(t, server, "/eingang/eintragen/speichern", form, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("save: %d", code)
	}
	body := waits(`name="name" value="Fog &amp; Sea"`, `name="mediums.0.track.1.name" value="Due"`, "gtin=4006381333931")
	if strings.Contains(body, "nonsense") {
		t.Error("a made-up kind is kept")
	}
	form.Set("datum", "soon")
	if code := post(t, server, "/eingang/eintragen/speichern", form, "same-origin"); code != http.StatusBadRequest {
		t.Errorf("a date that is none: %d", code)
	}

	if _, body := get(t, server, page+"&release_mbid="+enteredID, "de"); !strings.Contains(body, "Eingetragen als "+enteredID) || !strings.Contains(body, `name="other" value="`+enteredID+`"`) {
		t.Errorf("the new ID is not offered:\n%s", body)
	}
	if _, body := get(t, server, page+"&release_mbid=x", "de"); strings.Contains(body, "Eingetragen als") {
		t.Error("what is no ID is offered")
	}
	if code, _ := get(t, server, "/eingang/eintragen?folder=prepare/None", "de"); code != http.StatusNotFound {
		t.Errorf("no folder: %d", code)
	}
}

// The bookmarklet brings an album of VGMdb; the owner confirms it and takes
// a title from it. Discogs is off without a token (H-03 to H-05).
func TestEntrySources(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "prepare/Fog", ".flac", 2)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "prepare/Fog", Searched: time.Now(), Tries: 1}); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewDrafts(d).Set("Fog", model.Draft{Title: "Fog", Artist: "Ann"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	const vgmdb = "/eingang/eintragen/vgmdb"
	if _, body := get(t, server, vgmdb, "de"); !strings.Contains(body, `href="javascript:%28kontor%20=%3E`) || !strings.Contains(body, url.PathEscape(server.URL+vgmdb)) || !strings.Contains(body, "<option>prepare/Fog</option>") {
		t.Errorf("%s", body)
	}
	form := url.Values{"folder": {"prepare/Fog"}, "daten": {`{"url":"https://vgmdb.net/album/79","titles":{"ja":"霧 <b>"}}`}}
	if code := post(t, server, vgmdb, form, "cross-site"); code != http.StatusForbidden {
		t.Errorf("another site sends an album: %d", code)
	}
	if code := post(t, server, vgmdb, form, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("%d", code)
	}
	const page = "/eingang/eintragen?folder=prepare%2FFog"
	contains(t, server, page, `href="https://vgmdb.net/album/79"`, "霧 &lt;b&gt;", `name="aus.title" value="VGMdb (Japanese)"`, "KONTOR_DISCOGS_TOKEN",
		`<p class="sub">Jede Quelle hier steht auch als Link im Eintrag. Entferne eine`) // open, not folded: a wrong link cannot be taken back

	for _, c := range []struct {
		to, field, value string
		want             int
	}{
		{"uebernehmen", "aus.title", "VGMdb (Japanese)", http.StatusSeeOther},
		{"vergessen", "ort", "VGMdb", http.StatusSeeOther},
		{"discogs", "adresse", "https://www.discogs.com/release/1", http.StatusConflict},
	} {
		if code := post(t, server, "/eingang/eintragen/"+c.to, url.Values{"folder": {"prepare/Fog"}, c.field: {c.value}}, "same-origin"); code != c.want {
			t.Errorf("%s: %d", c.to, code)
		}
	}
	if _, body := get(t, server, page, "de"); !strings.Contains(body, `name="titel" value="霧 &lt;b&gt;"`) || strings.Contains(body, "vgmdb.net/album") {
		t.Errorf("%s", body)
	}
}

// contains checks that a page shows every part.
func contains(t *testing.T, server *httptest.Server, page string, parts ...string) {
	t.Helper()
	_, body := get(t, server, page, "de")
	for _, part := range parts {
		if !strings.Contains(body, part) {
			t.Errorf("no %q:\n%s", part, body)
		}
	}
}
