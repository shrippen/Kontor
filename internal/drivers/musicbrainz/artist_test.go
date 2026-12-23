package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

// client asks a server of the test, without waiting.
func client(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	c := New(srv.URL, "test")
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	return c
}

func file(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestArtists(t *testing.T) {
	body := file(t, "artists.json")
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if query := r.URL.Query().Get("query"); r.URL.Path != "/artist" || query != `"Ann \"the\" Bo\\"` {
			t.Errorf("asked %s for %s", r.URL.Path, query)
		}
		w.Write(body)
	})

	got, err := c.Artists(context.Background(), `Ann "the" Bo\`)
	want := []model.Artist{
		{ID: "aaaaaaaa-0000-0000-0000-000000000001", Name: "Night Ferry", Comment: "piano duo", Country: "JP", Score: 100},
		{ID: "aaaaaaaa-0000-0000-0000-000000000002", Name: "The Night Ferry", Score: 62},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}

	if _, err := c.Artists(context.Background(), " "); !errors.Is(err, errName) {
		t.Errorf("no name: %v", err)
	}
}

func TestDiscography(t *testing.T) {
	pages := map[string][]byte{"0": file(t, "release-groups-1.json"), "2": file(t, "release-groups-2.json")}
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/release-group" || q.Get("artist") != id || q.Get("limit") != "100" || q.Get("fmt") != "json" {
			t.Errorf("asked %s", r.URL)
		}
		w.Write(pages[q.Get("offset")])
	})

	got, err := c.Discography(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.ReleaseGroup{
		{ID: "bbbbbbbb-0000-0000-0000-000000000001", Title: "Open Sea", Type: "Album", Secondary: []string{}, FirstDate: "2026-12-23"},
		{ID: "bbbbbbbb-0000-0000-0000-000000000002", Title: "Harbour", Type: "Album", Secondary: []string{"Compilation", "Live"}, FirstDate: "2026-12", Comment: "tour edition"},
		{ID: "bbbbbbbb-0000-0000-0000-000000000003", Title: "Fog", Secondary: []string{}, FirstDate: "2026"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}

	if _, err := c.Discography(context.Background(), "../release"); !errors.Is(err, ErrID) {
		t.Errorf("no ID: %v", err)
	}
}

// A count that is never reached must not ask forever; what is missing is said.
func TestDiscographyEnds(t *testing.T) {
	asked := 0
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Write([]byte(`{"release-group-count": 100000, "release-groups": [{"id": "` + strconv.Itoa(asked) + `"}]}`))
	})

	got, err := c.Discography(context.Background(), id)
	if !errors.Is(err, ErrCut) || len(got) != maxPages || asked != maxPages {
		t.Errorf("%d groups after %d requests: %v", len(got), asked, err)
	}
}
