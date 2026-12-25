package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// With nothing but folders whose search fails, the inbox page names them,
// folded, and does not say that there is none.
func TestInboxFailing(t *testing.T) {
	mb := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
		http.Error(out, "gone", http.StatusForbidden)
	}))
	t.Cleanup(mb.Close)
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, nil, musicbrainz.New(mb.URL, "test"))
	testkit.Album(t, folders, "prepare/x", ".flac", 1)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}

	_, body := get(t, server, "/eingang", "de")
	for _, want := range []string{"<summary>Noch nicht gelistete Ordner: 1</summary>", "Suche gescheitert; Kontor versucht es weiter.", "<code>prepare/x</code>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, "liegt noch kein Ordner") {
		t.Error("the page says there is no folder")
	}
}
