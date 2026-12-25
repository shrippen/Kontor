package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// With nothing but folders whose search fails, the inbox page names them,
// folded, and does not say that there is none. A row says it too, with the
// date of the next search where one lies ahead.
func TestInboxFailing(t *testing.T) {
	var down atomic.Bool
	mb := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			http.Error(out, "gone", http.StatusForbidden)
			return
		}
		_, _ = out.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, nil, musicbrainz.New(mb.URL, "test"))
	served(t, in) // else the page shows no dates
	page := func(after time.Duration, want ...string) string {
		t.Helper()
		if err := in.Pass(context.Background(), time.Now().Add(after), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		_, body := get(t, server, "/eingang", "de")
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("the page lacks %q", text)
			}
		}
		return body
	}

	down.Store(true)
	testkit.Album(t, folders, "prepare/x", ".flac", 1)
	body := page(2*neverQuiet, "<summary>Ordner, deren Suche scheitert: 1</summary>", "<p>Suche gescheitert; Kontor versucht es weiter.</p>", "<code>prepare/x</code>")
	if strings.Contains(body, "liegt noch kein Ordner") {
		t.Error("the page says there is no folder")
	}

	down.Store(false)
	page(2 * neverQuiet)
	down.Store(true)
	page(26*time.Hour, `<p class="sub">Suche gescheitert; nächste Suche: `)

	testkit.Album(t, folders, "prepare/x", ".flac", 2)
	page(27*time.Hour, `<p class="sub">Suche gescheitert; Kontor versucht es weiter.</p>`)
}
