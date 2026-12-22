package musicbrainz

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

func TestSpellings(t *testing.T) {
	for address, want := range map[string][]string{
		"http://deezer.com/de/album/12/?utm=1": {"http://deezer.com/de/album/12/?utm=1", "https://deezer.com/de/album/12", "https://www.deezer.com/album/12"},
		"https://listen.tidal.com/album/12/u":  {"https://tidal.com/album/12"},
		"https://www.discogs.com/release/1-A":  {"https://www.discogs.com/release/1"},
		"http://vgmdb.net/album/12#credits":    {"https://vgmdb.net/album/12"},
		"https://duo.bandcamp.com/album/fog":   {"https://duo.bandcamp.com/album/fog"},
		"https://shop.example/item?id=12":      {"https://shop.example/item?id=12"},
	} {
		got := spellings(address)
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: %q missing in %q", address, w, got)
			}
		}
	}
}

func TestByAddress(t *testing.T) {
	const fog = `{"relations":[{"type":"discogs","ended":true,"release":{"id":"a","title":"Fog","date":"2001-02","country":"DE"}},{"type":"x","release":{"id":"b","title":"Fog 2","date":"","country":null}}]}`
	status, answer := http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/url" || r.URL.Query().Get("inc") != "release-rels" || !slices.Contains(r.URL.Query()["resource"], "https://www.deezer.com/album/12") {
			t.Errorf("asked %s", r.URL)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()

	want := []model.Candidate{{ReleaseID: "a", Title: "Fog", Year: 2001, Country: "DE"}, {ReleaseID: "b", Title: "Fog 2"}}
	for name, c := range map[string]struct {
		status int
		answer string
		want   []model.Candidate
	}{
		"one address":     {http.StatusOK, fog, want},
		"several, a twin": {http.StatusOK, `{"url-count":2,"urls":[` + fog + `,` + fog + `]}`, want},
		"none of several": {http.StatusOK, `{"url-count":0,"urls":[]}`, nil},
		"unknown":         {http.StatusNotFound, `{"error":"Not Found"}`, nil},
	} {
		status, answer = c.status, c.answer
		client := New(srv.URL, "test")
		got, err := client.ByAddress(context.Background(), "https://www.deezer.com/album/12")
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// An address may carry a key: no failure names it, whatever fails.
func TestByAddressKeepsSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	refusing, gone := New(srv.URL, "test"), New("http://127.0.0.1:1", "test")
	gone.pause = 0
	gone.limiter.SetLimit(1000)
	for name, client := range map[string]*Client{"refused": refusing, "no network": gone} {
		_, err := client.ByAddress(context.Background(), "https://shop.example/SECRET?token=SECRET")
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", name, err)
		}
	}
	srv.Close()
}

// A page of a whole label may name hundreds; each costs a request.
func TestByAddressLimit(t *testing.T) {
	var relations []string
	for i := range 3 * searchLimit {
		relations = append(relations, fmt.Sprintf(`{"release":{"id":"%d"}}`, i))
	}
	got, err := linked([]byte(`{"relations":[` + strings.Join(relations, ",") + `]}`))
	if err != nil || len(got) != searchLimit {
		t.Errorf("%d releases, %v, want %d", len(got), err, searchLimit)
	}
}
