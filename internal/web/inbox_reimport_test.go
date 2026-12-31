package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// An import of auto MusicBrainz was too busy for says that Kontor tries it again.
func TestInboxReimportShown(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "auto/Fog", ".flac", 1)
	var busy atomic.Bool
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if busy.Load() {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"count":0,"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, sungLyrics{}.songs, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	pass := func(mode inbox.Mode) {
		t.Helper()
		if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), mode); err != nil {
			t.Fatal(err)
		}
	}
	pass(inbox.OnlySearch)

	// The search found a sure release.
	matches := repos.NewMatches(d)
	found := func() {
		t.Helper()
		all, err := matches.All()
		if err != nil {
			t.Fatal(err)
		}
		sure := all["auto/Fog"]
		sure.Candidates = []model.Candidate{{ReleaseID: "11111111-2222-3333-4444-555555555555", Title: "Fog", Artist: "Ann", Match: 99}}
		if err := matches.Set(sure); err != nil {
			t.Fatal(err)
		}
	}
	found()
	watching(t, in)
	if body := pageHas(t, server, "Fog"); strings.Contains(body, "Einlagern ging gerade nicht") {
		t.Errorf("said before any try:\n%s", body)
	}

	gone := func(when string) {
		t.Helper()
		if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, "Einlagern ging gerade nicht") {
			t.Errorf("said %s:\n%s", when, body)
		}
	}

	busy.Store(true)
	pass(inbox.AlsoImport)
	body := pageHas(t, server, "Einlagern ging gerade nicht")
	_, english := get(t, server, "/eingang", "en")
	for page, want := range map[string]string{
		body:    `Einlagern ging gerade nicht; Kontor versucht es spätestens um \d\d:\d\d Uhr wieder\.`,
		english: `Storing did not work just now; Kontor tries again by \d\d:\d\d\.`,
	} {
		if !regexp.MustCompile(want).MatchString(page) {
			t.Errorf("%q missing:\n%s", want, page)
		}
	}

	// After a database copy was put back nothing is imported.
	if _, err := d.Exec("INSERT INTO meta (name, value) VALUES (?, '1')", db.MetaResting); err != nil {
		t.Fatal(err)
	}
	gone("at rest")
	if _, err := d.Exec("DELETE FROM meta WHERE name = ?", db.MetaResting); err != nil {
		t.Fatal(err)
	}
	pageHas(t, server, "Einlagern ging gerade nicht")

	// The folder changed and was searched anew: nothing was tried on it yet.
	busy.Store(false)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "auto/Fog/late.flac"), nil)
	pass(inbox.OnlySearch)
	found()
	gone("after a change")
}
