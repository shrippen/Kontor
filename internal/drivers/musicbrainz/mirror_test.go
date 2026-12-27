package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"golang.org/x/time/rate"
)

func TestPerSecond(t *testing.T) {
	c := New("http://mirror.invalid/ws/2/", "test")
	c.PerSecond(20)
	if c.limiter.Limit() != rate.Limit(20) || c.limiter.Burst() != 1 {
		t.Errorf("limit %v, burst %d", c.limiter.Limit(), c.limiter.Burst())
	}
}

// A mirror may move within its host, but never sends Kontor on to another.
func TestRedirect(t *testing.T) {
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	t.Cleanup(other.Close)
	// The same machine under another name is another host.
	away, err := url.Parse(other.URL)
	if err != nil {
		t.Fatal(err)
	}
	away.Host = "localhost:" + away.Port()

	body := sample(t)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away/release/" + id:
			http.Redirect(w, r, away.String(), http.StatusMovedPermanently)
		case "/moved/release/" + id:
			http.Redirect(w, r, "/release/"+id, http.StatusMovedPermanently)
		case "/loop/release/" + id:
			http.Redirect(w, r, r.URL.Path, http.StatusFound)
		default:
			w.Write([]byte(body))
		}
	}))
	t.Cleanup(mirror.Close)

	for path, want := range map[string]error{"/away": ErrRefused, "/loop": ErrRefused, "/moved": nil} {
		c := New(mirror.URL+path, "test")
		c.PerSecond(50)
		if _, err := c.Release(context.Background(), id); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	if asked != 0 {
		t.Errorf("the other host was asked %d times", asked)
	}
}
