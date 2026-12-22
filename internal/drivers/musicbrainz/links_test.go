package musicbrainz

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

func TestAlbumLink(t *testing.T) {
	const spotify = "0aBcDeFgHiJkLmNoPqRsT1"
	for address, want := range map[string]string{
		"https://www.discogs.com/release/123":               "DISCOGS_ALBUMID=123",
		"http://discogs.com/release/123-Test-Duo-Ferry/":    "DISCOGS_ALBUMID=123",
		"https://www.discogs.com/de/release/123?ev=rb":      "DISCOGS_ALBUMID=123",
		"http://www.discogs.com/Test-Duo-Ferry/release/123": "DISCOGS_ALBUMID=123",
		"https://www.discogs.com/master/123":                "",
		"https://www.discogs.com/artist/123-Test-Duo":       "",
		"https://www.discogs.com/search/?q=release":         "",
		"https://notdiscogs.com/release/123":                "",
		"ftp://www.discogs.com/release/123":                 "",

		"https://duo.bandcamp.com/album/night-ferry":          "BANDCAMP_ALBUM_ID=https://duo.bandcamp.com/album/night-ferry",
		"http://Duo.bandcamp.com/album/night-ferry/?from=x#t": "BANDCAMP_ALBUM_ID=https://duo.bandcamp.com/album/night-ferry",
		"https://duo.bandcamp.com/album/caf%C3%A9":            "BANDCAMP_ALBUM_ID=https://duo.bandcamp.com/album/caf%C3%A9",
		"https://duo.bandcamp.com/":                           "",
		"https://duo.bandcamp.com/track/harbour":              "",
		"https://bandcamp.com/search?q=duo":                   "",

		"https://open.spotify.com/album/" + spotify:                   "SPOTIFY_ALBUM_ID=" + spotify,
		"http://play.spotify.com/album/" + spotify + "/":              "SPOTIFY_ALBUM_ID=" + spotify,
		"https://open.spotify.com/intl-de/album/" + spotify + "?si=1": "SPOTIFY_ALBUM_ID=" + spotify,
		"https://open.spotify.com/artist/" + spotify:                  "",
		"https://open.spotify.com/search/night%20ferry":               "",

		"https://www.deezer.com/album/123":      "DEEZER_ALBUM_ID=123",
		"http://deezer.com/de/album/123/?utm=1": "DEEZER_ALBUM_ID=123",
		"https://www.deezer.com/artist/123":     "",
		"https://www.deezer.com/track/123":      "",

		"https://www.beatport.com/release/night-ferry/123":     "BEATPORT_ALBUM_ID=123",
		"http://classic.beatport.com/release/night-ferry/123/": "BEATPORT_ALBUM_ID=123",
		"https://pro.beatport.com/release/night-ferry/123?x=1": "BEATPORT_ALBUM_ID=123",
		"https://www.beatport.com/de/release/night-ferry/123":  "BEATPORT_ALBUM_ID=123",
		"https://www.beatport.com/artist/test-duo/123":         "",
		"https://www.beatport.com/track/harbour/123":           "",

		"https://tidal.com/album/123":            "TIDAL_ALBUM_ID=123",
		"http://listen.tidal.com/album/123/":     "TIDAL_ALBUM_ID=123",
		"https://tidal.com/browse/album/123?u=1": "TIDAL_ALBUM_ID=123",
		"https://store.tidal.com/de/album/123":   "TIDAL_ALBUM_ID=123",
		"https://tidal.com/album/123/u":          "TIDAL_ALBUM_ID=123",
		"https://tidal.com/browse/artist/123":    "",

		"https://example.org/album/123": "",
		"":                              "",
	} {
		got := ""
		if tag, value, ok := albumLink(address); ok {
			got = tag + "=" + value
		}
		if got != want {
			t.Errorf("%q: %q, want %q", address, got, want)
		}
	}
}

// fetch loads a sample release through the driver.
func fetch(t *testing.T, file string) model.Release {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("inc"), "url-rels") {
			t.Errorf("relations not asked for: %s", r.URL)
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)

	c := New(srv.URL, "test")
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	release, err := c.Release(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return release
}

// The IDs go onto every track; an ended or a master link does not count,
// and of two the first does. Nothing else of the proposal or the score
// changes with the relations (E-19).
func TestReleaseLinks(t *testing.T) {
	plain, linked := fetch(t, "testdata/release.json"), fetch(t, "testdata/links.json")

	links := model.Tags{
		"DISCOGS_ALBUMID":   {"1234567"},
		"BANDCAMP_ALBUM_ID": {"https://testduo.bandcamp.com/album/night-ferry"},
		"SPOTIFY_ALBUM_ID":  {"0aBcDeFgHiJkLmNoPqRsT1"},
		"DEEZER_ALBUM_ID":   {"7654321"},
		"BEATPORT_ALBUM_ID": {"2468"},
		"TIDAL_ALBUM_ID":    {"13579"},
	}
	files := make([]model.Tags, len(plain.Tracks))
	for i, track := range plain.Tracks {
		files[i] = track.Tags
		want := maps.Clone(track.Tags)
		maps.Copy(want, links)
		if got := linked.Tracks[i].Tags; !reflect.DeepEqual(got, want) {
			t.Errorf("track %d: %v, want %v", i+1, got, want)
		}
		for name := range links {
			if _, there := track.Tags[name]; there || wrkit.NormKey(name) != name {
				t.Errorf("%s: proposed without a link, or spelled otherwise", name)
			}
		}
	}
	if before, after := wrkit.Similarity(files, plain), wrkit.Similarity(files, linked); before != after {
		t.Errorf("score %v, with relations %v", before, after)
	}
}
