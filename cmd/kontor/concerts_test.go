package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// openedForConcerts is the program with a place for concerts, or none, and a
// Ticketmaster key, or none.
func openedForConcerts(t *testing.T, place, key string) *app {
	t.Helper()
	config(t, testkit.Folders(t), false)
	t.Setenv(ticketmasterKeyEnv, key)
	path := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	if err := os.WriteFile(path, append(readFile(t, path), "\n"+place...), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

const somewhere = "concerts: {latitude: 10, longitude: 10}\n"

func TestConcertsWired(t *testing.T) {
	for name, c := range map[string]struct {
		place, key  string
		on, tickets bool
	}{
		"off":        {"", "key", false, false},
		"no key":     {somewhere, "", true, false},
		"with a key": {somewhere, "key", true, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := openedForConcerts(t, c.place, c.key)
			if a.concerts.On() != c.on || !private(a.concerts, "parts", "Tickets").IsNil() != c.tickets {
				t.Error("on", a.concerts.On())
			}
			used := slices.Contains(a.outside.names(), model.ServiceTicketmaster)
			heard, ok := (&ear{hosts: hostsOf(a)}).name(&url.URL{Host: "app.ticketmaster.com"})
			if used != c.tickets || !ok || heard != model.ServiceTicketmaster {
				t.Error("on health:", used, heard)
			}
			if !slices.ContainsFunc(a.queueTable(), func(r queueRow) bool { return r.queue == a.concertAsks && r.served == servedAlways }) {
				t.Error("its queue is not served")
			}
			if err := a.concerts.Ask(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// With "Entdecken" off, the concerts read the plays themselves and ask about
// the artists heard.
func TestConcertsReadThePlays(t *testing.T) {
	const heard = "00000000-0000-0000-0000-000000000001"
	var asked []string
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("query"))
		io.WriteString(w, `{"count":0,"events":[]}`)
	}))
	t.Cleanup(mb.Close)
	withNavidrome(t, testkit.Folders(t), false, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"subsonic-response":{"status":"ok","albumList2":{"album":[{"artist":"Ann","playCount":3}]}}}`)
	})
	t.Setenv(ticketmasterKeyEnv, "")
	path := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text := append(readFile(t, path), "discover: false\nmusicbrainz: {url: "+mb.URL+"}\n"+somewhere...)
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	album := model.Entry{Album: model.Album{Folder: "Ann/One", Artist: "Ann", Title: "One", Tracks: 1},
		Tracks: []model.TrackRow{{Name: "01.flac", Tags: model.Tags{model.TagAlbumArtistID: {heard}}}}}
	if err := repos.NewAlbums(a.db).Put([]model.Entry{album}); err != nil {
		t.Fatal(err)
	}

	if err := a.concerts.Run(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], heard) {
		t.Errorf("asked MusicBrainz %q, want about %s", asked, heard)
	}
}
