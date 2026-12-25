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

// A failed search is said at the row itself, not only behind its button, and
// is no failed try on the album. The folders not listed are a fold of the
// music, not of the audiobooks.
func TestInboxFailingRows(t *testing.T) {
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
	served(t, in)
	pass := func(after time.Duration) {
		t.Helper()
		if err := in.Pass(context.Background(), time.Now().Add(after), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
	}
	page := func(path string) string {
		t.Helper()
		_, body := get(t, server, path, "de")
		return body
	}

	// Never found yet: only the fold names it.
	down.Store(true)
	testkit.Album(t, folders, "prepare/x", ".flac", 1)
	pass(2 * neverQuiet)
	const unlisted = "<summary>Ordner, deren Suche scheitert: 1</summary>"
	if body := page("/eingang?art=musik"); !strings.Contains(body, unlisted) || strings.Contains(body, "Keine Musik wartet") {
		t.Errorf("the music lacks the fold, or says there is none:\n%s", body)
	}
	if body := page("/eingang?art=hoerbuecher"); strings.Contains(body, unlisted) {
		t.Error("the audiobooks name a folder of the music")
	}

	down.Store(false)
	pass(2 * neverQuiet)
	down.Store(true)
	pass(26 * time.Hour)
	_, row, found := strings.Cut(page("/eingang"), `data-item="prepare/x"`)
	row, _, _ = strings.Cut(row, `<details class="actions"`)
	if !found || !strings.Contains(row, "Suche gescheitert; nächste Suche: ") || strings.Contains(row, "letzter Versuch") {
		t.Errorf("the row says:\n%s", row)
	}
}
