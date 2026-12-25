package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

const knownRelease = "11111111-2222-3333-4444-555555555555"

// An automatic preview takes what was answered before, "unknown" too; the
// owner's preview with a release and search always ask (A-14).
func TestAnswersInPreview(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)

	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch {
		case r.URL.Query().Has("query"):
			w.Write([]byte(`{"releases":[]}`))
		case strings.HasSuffix(r.URL.Path, knownRelease):
			w.Write(release)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)
	a.inbox.Remember(repos.NewAnswers(a.db), time.Hour, time.Hour)

	preview := func(release string, origin model.ChangeOrigin, want int32) error {
		t.Helper()
		_, err := a.inbox.Preview(context.Background(), "new album", release, origin)
		if got := asked.Load(); got != want {
			t.Errorf("%s by %s: %d questions, want %d", release, origin, got, want)
		}
		return err
	}
	for _, c := range []struct {
		origin model.ChangeOrigin
		asked  int32
	}{{model.OriginAuto, 1}, {model.OriginAuto, 1}, {model.OriginOwner, 2}, {model.OriginAuto, 2}} {
		if err := preview(knownRelease, c.origin, c.asked); err != nil {
			t.Fatal(err)
		}
	}

	// Unknown to MusicBrainz: kept, and said the same way from memory.
	for range 2 {
		unknown := "22222222-2222-3333-4444-555555555555"
		if err := preview(unknown, model.OriginAuto, 3); !errors.Is(err, musicbrainz.ErrNotFound) {
			t.Errorf("unknown release: %v", err)
		}
	}

	for want := int32(4); want <= 5; want++ {
		found, err := a.inbox.Search(context.Background(), "new album")
		if err != nil || len(found) != 0 || asked.Load() != want {
			t.Errorf("search: %d found, %v, %d questions, want %d", len(found), err, asked.Load(), want)
		}
	}
}
