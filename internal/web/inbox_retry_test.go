package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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

// A preview MusicBrainz was too busy for says when it is tried again, in the
// row and in place of the advice; the stored words stay folded.
func TestInboxRetryShown(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	testkit.Album(t, folders, "preview/Fog", ".flac", 1)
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
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, d)
	watching(t, in)

	busy.Store(true)
	form := url.Values{"folder": {"preview/Fog"}, "other": {"11111111-2222-3333-4444-555555555555"}}
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusSeeOther {
		t.Fatalf("preview: %d, want 303", got)
	}
	body := pageHas(t, server, "Neuer Versuch um ")

	_, english := get(t, server, "/eingang", "en")
	for lang, page := range map[string]struct {
		body string
		want []string
	}{
		"de": {body, []string{`Neuer Versuch um \d\d:\d\d Uhr \(1 von 3\)`,
			`MusicBrainz war überlastet oder nicht erreichbar\. Kontor versucht es um \d\d:\d\d Uhr noch einmal \(1 von 3\)\.`,
			`neuer Versuch folgt`, `<details[^>]*>(?s).*?MusicBrainz is busy \(status 503\)`}},
		"en": {english, []string{`Next try at \d\d:\d\d \(1 of 3\)`,
			`MusicBrainz was busy or not reachable\. Kontor tries again at \d\d:\d\d \(1 of 3\)\.`, `will try again`}},
	} {
		for _, want := range page.want {
			if !regexp.MustCompile(want).MatchString(page.body) {
				t.Errorf("%s: %q missing:\n%s", lang, want, page.body)
			}
		}
	}
	if strings.Contains(body, "Versuch es später noch einmal") {
		t.Error("the owner is told to try again himself")
	}

	// Time passing alone leaves the stamp.
	_, first := get(t, server, "/eingang/stand", "de")
	time.Sleep(time.Second)
	if _, later := get(t, server, "/eingang/stand", "de"); later != first {
		t.Errorf("stamp %s, then %s", first, later)
	}
}
