package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// A sure release found for an album in prepare goes out as one message,
// and not again after a restart (W-03).
func TestHitTold(t *testing.T) {
	var sent []string
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, string(body))
	}))
	defer target.Close()
	t.Setenv(notifyEnv, target.URL)

	a, folders, matches := autoApp(t, "prepare/Fog")
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	rules.Sure = 1 // any score counts
	srv := counting(t, new(int))

	for _, day := range []time.Duration{0, 30 * 24 * time.Hour} {
		mb := testkit.Unpaced(musicbrainz.New(srv.URL, "test"))
		a.inbox = inbox.New(folders, mb, nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)
		artists := newWatch(a.db, mb, a.inbox, a.fetch) // a start of the program
		now := time.Now().Add(2*time.Minute + day)
		if err := a.inbox.Pass(context.Background(), now, inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		if err := artists.Pass(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if len(stored(t, matches)["prepare/Fog"].Candidates) == 0 || len(sent) != 1 || !strings.Contains(sent[0], "prepare/Fog") {
		t.Errorf("sent %q", sent)
	}
}
