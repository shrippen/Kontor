package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

const id = "11111111-2222-3333-4444-555555555555"

// server answers with these states in turn, then with the sample release.
func server(t *testing.T, body string, states ...int) *Client {
	t.Helper()
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/release/"+id || r.UserAgent() != "kontor/test" {
			t.Errorf("asked %s as %s", r.URL.Path, r.UserAgent())
		}
		count++
		if count <= len(states) {
			w.WriteHeader(states[count-1])
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	c := New(srv.URL+"/", "test")
	c.pause = time.Millisecond
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	return c
}

func sample(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRelease(t *testing.T) {
	rel, err := server(t, sample(t), http.StatusServiceUnavailable, http.StatusTooManyRequests).Release(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rel.Tracks) != 2 {
		t.Fatalf("%d tracks: the DVD does not count", len(rel.Tracks))
	}

	tags := rel.Tracks[1].Tags
	for name, want := range map[string][]string{
		"TITLE": {"Open Sea"}, "TRACKNUMBER": {"2"}, "ALBUM": {"Night Ferry"}, "DATE": {"2018-05-04"}, "ORIGINALDATE": {"2017"},
		"RELEASECOUNTRY": {"JP"}, "RELEASETYPE": {"album", "soundtrack"}, "MUSICBRAINZ_ALBUMCOMMENT": {"limited"},
	} {
		if !reflect.DeepEqual(tags[name], want) {
			t.Errorf("%s: %q, want %q", name, tags[name], want)
		}
	}

	// What the release does not say stays: these must not be in the proposal.
	for _, name := range []string{"BARCODE", "GENRE", "LABEL", "CATALOGNUMBER", "ISRC", "COMPOSER", "REMIXER", "CONDUCTOR"} {
		if values, known := tags[name]; known {
			t.Errorf("%s would become %q", name, values)
		}
	}
	// But "no subtitle" is said by leaving it out.
	if values, known := tags["DISCSUBTITLE"]; !known || len(values) != 0 {
		t.Errorf("an old subtitle would stay: %v", values)
	}
}

// The address of a release on musicbrainz.org does as well as its ID
// (E-07), as copied from the browser.
func TestReleaseByAddress(t *testing.T) {
	for _, address := range []string{
		"https://musicbrainz.org/release/" + id,
		"https://musicbrainz.org/release/" + id + "/",
		"http://musicbrainz.org/release/" + id + "?tab=details",
		"https://musicbrainz.org/release/" + id + "/cover-art",
		"  " + strings.ToUpper(id) + "\n",
	} {
		if _, err := server(t, sample(t)).Release(context.Background(), address); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
	// Not a release: an artist's address is refused.
	if _, err := server(t, "").Release(context.Background(), "https://musicbrainz.org/artist/"+id); !errors.Is(err, ErrID) {
		t.Errorf("artist: %v", err)
	}
}

func TestReleaseErrors(t *testing.T) {
	busy := http.StatusServiceUnavailable
	for name, c := range map[string]struct {
		client *Client
		want   error
	}{
		"unknown":   {server(t, "", http.StatusNotFound), ErrNotFound},
		"busy":      {server(t, "", busy, busy, busy, busy, busy), ErrBusy},
		"no tracks": {server(t, `{"id":"x","media":[]}`), wrkit.ErrNoTracks},
	} {
		if _, err := c.client.Release(context.Background(), id); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := server(t, "").Release(context.Background(), "../artist/x"); !errors.Is(err, ErrID) {
		t.Errorf("bad id: %v", err)
	}
}

// A dropped connection is tried again like a busy server: the network
// often is gone only for a moment (A-12).
func TestReleaseAfterDrop(t *testing.T) {
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.Write([]byte(sample(t)))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/", "test")
	c.pause = time.Millisecond
	c.limiter = rate.NewLimiter(rate.Inf, 1)

	if _, err := c.Release(context.Background(), id); err != nil {
		t.Errorf("after a dropped connection: %v", err)
	}
}

// A busy server's Retry-After is kept, so Kontor does not ask too early.
func TestRetryAfter(t *testing.T) {
	var asked []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, time.Now())
		if len(asked) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(sample(t)))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/", "test")
	c.pause = time.Millisecond
	c.limiter = rate.NewLimiter(rate.Inf, 1)

	if _, err := c.Release(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if waited := asked[1].Sub(asked[0]); waited < time.Second {
		t.Errorf("asked again after %v, Retry-After said 1s", waited)
	}
}

// A connection that breaks in the middle of the answer is tried again too.
func TestReleaseAfterCutBody(t *testing.T) {
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			w.Header().Set("Content-Length", "100000")
			w.Write([]byte(`{"id":`))
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.Write([]byte(sample(t)))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/", "test")
	c.pause = time.Millisecond
	c.limiter = rate.NewLimiter(rate.Inf, 1)

	if _, err := c.Release(context.Background(), id); err != nil {
		t.Errorf("after a cut answer: %v", err)
	}
}

// What waiting cannot change, such as an unknown scheme, is asked once.
func TestNoRetryForWrongAddress(t *testing.T) {
	c := New("ftp://example.invalid/", "test")
	c.pause = time.Hour // a second try would hang the test
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	if _, err := c.Release(context.Background(), id); err == nil {
		t.Error("ftp answered")
	}
}

// Search asks for album and artist as phrases, at most five releases, and
// returns them in MusicBrainz' order with what tells them apart.
func TestSearch(t *testing.T) {
	data, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var asked url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/release" {
			t.Errorf("asked %s", r.URL.Path)
		}
		asked = r.URL.Query()
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/", "test")
	c.limiter = rate.NewLimiter(rate.Inf, 1)

	found, err := c.Search(context.Background(), model.Query{Artist: `Ann "the" Bo`, Album: "Fog & Sea", Tracks: 11})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := asked.Get("query"), `release:"Fog & Sea" AND artist:"Ann \"the\" Bo" tracks:11`; got != want {
		t.Errorf("query %s, want %s", got, want)
	}
	if asked.Get("limit") != "5" || asked.Get("fmt") != "json" {
		t.Errorf("asked %v", asked)
	}

	want := []model.Candidate{
		{ReleaseID: "aaaaaaaa-0000-0000-0000-000000000001", Title: "Fog & Sea", Artist: "Ann & Bo", Year: 1994, Country: "DE",
			Label: "Harbour Records", CatalogNumber: "FS-1", Format: "CD", Tracks: 11, Score: 100},
		{ReleaseID: "aaaaaaaa-0000-0000-0000-000000000002", Title: "Fog & Sea", Artist: "Ann", Year: 2001,
			Format: "Digital Media", Tracks: 13, Score: 87},
	}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("found %+v\nwant %+v", found, want)
	}
}

// Without album or artist there is nothing to search.
func TestSearchNeedsNames(t *testing.T) {
	c := New("http://127.0.0.1:1/", "test")
	if _, err := c.Search(context.Background(), model.Query{Album: "One"}); !errors.Is(err, errQuery) {
		t.Errorf("got %v", err)
	}
}

func TestReleaseIDOf(t *testing.T) {
	for text, ok := range map[string]bool{
		id: true, " " + strings.ToUpper(id) + " ": true, "https://musicbrainz.org/release/" + id + "/cover-art": true,
		"nonsense": false, "https://musicbrainz.org/release-group/" + id: false, "": false,
	} {
		if got, is := ReleaseID(text); is != ok || ok && got != id {
			t.Errorf("%q: %q, %v", text, got, is)
		}
	}
}

// The country of an artist comes with the answer for the release: no further
// request. An answer without the field counts as of no country.
func TestReleaseCountry(t *testing.T) {
	for country, want := range map[string]string{`,"country":"CZ"`: "Czech Philharmonic", `,"country":"DE"`: "Česká filharmonie", `,"country":null`: "Česká filharmonie", "": "Česká filharmonie"} {
		body := `{"id":"` + id + `","artist-credit":[{"name":"Česká filharmonie","artist":{"id":"c","name":"Česká filharmonie"` + country + `,
			"aliases":[{"locale":"en","type":"Artist name","primary":true,"name":"Czech Philharmonic"}]}}],"media":[{"tracks":[{"position":1,"title":"One"}]}]}`
		release, err := server(t, body).Release(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		got := wrkit.NamedArtists(release, settings.DefaultArtistLanguage())
		if is := wrkit.Get(got.Tracks[0].Tags, model.TagAlbumArtist); is != want {
			t.Errorf("%s: %q, want %q", country, is, want)
		}
	}
}

// A server that cannot be reached counts as busy: the same request may work
// later.
func TestReleaseUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := New(srv.URL+"/", "test")
	c.pause = 0
	c.limiter = rate.NewLimiter(rate.Inf, 1)

	if _, err := c.Release(context.Background(), id); !errors.Is(err, ErrBusy) {
		t.Errorf("unreachable: %v", err)
	}
}
