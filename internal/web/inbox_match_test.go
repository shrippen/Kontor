package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// foundInbox is an inbox of one folder whose search found these releases.
func foundInbox(t *testing.T, candidates ...model.Candidate) *httptest.Server {
	t.Helper()
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "preview/Odd", ".flac", 2)
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"count":0,"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, in := serveAsking(t, d, lib, folders, sungLyrics{}.songs, testkit.Unpaced(musicbrainz.New(mb.URL, "test")))
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(d)
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		f.Candidates, f.Searched = candidates, time.Now()
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	watching(t, in)
	return server
}

// One release is nothing to choose from: the row offers to check it, and says
// what the percent compares and what lowers it (Q2-19).
func TestInboxOneUnsure(t *testing.T) {
	server := foundInbox(t, model.Candidate{ReleaseID: "a", Title: "Vantage", Artist: "Seewarte", Match: 22, Tracks: 3, Missing: 1, Unlike: model.Unlike{Album: true, Tracks: 2, Lacking: 3}})
	page := pageHas(t, server, "Vantage")
	for _, want := range []string{`>Prüfen</summary>`, `>prüfen</span>`, "22 % Übereinstimmung", "Kontor vergleicht", "Der Albumname ist anders.", "2 Titel heißen anders.", "Bei 3 Titeln fehlt Name oder Künstler in den Dateien.", "1 Titel dieser Ausgabe fehlt"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q", want)
		}
	}
	for _, unwanted := range []string{`>Zuordnen</summary>`, `>wählen</span>`} {
		if strings.Contains(page, unwanted) {
			t.Errorf("still %q", unwanted)
		}
	}
}

// Of two, the owner chooses.
func TestInboxTwoUnsure(t *testing.T) {
	server := foundInbox(t, model.Candidate{ReleaseID: "a", Title: "Vantage", Match: 22}, model.Candidate{ReleaseID: "b", Title: "Vantage II", Match: 20})
	page := pageHas(t, server, "Vantage")
	if !strings.Contains(page, `>Zuordnen</summary>`) || !strings.Contains(page, `>wählen</span>`) {
		t.Errorf("not to be chosen:\n%s", page)
	}
}
