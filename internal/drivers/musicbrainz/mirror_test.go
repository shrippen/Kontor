package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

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

// Each step of a redirect is a request too, e.g. from http to https.
func TestRedirectKeepsPace(t *testing.T) {
	const perSecond = 5
	body := sample(t)
	var times []time.Time
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		times = append(times, time.Now())
		if len(times) < 3 {
			http.Redirect(w, r, r.URL.Path, http.StatusFound)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(mirror.Close)

	c := New(mirror.URL, "test")
	c.PerSecond(perSecond)
	if _, err := c.Release(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if len(times) != 3 {
		t.Fatalf("%d requests, want 3", len(times))
	}
	// Two waits lie between three requests; the first may be late to arrive.
	if took, want := times[2].Sub(times[0]), 2*time.Second/perSecond*3/4; took < want {
		t.Errorf("three requests in %v, want at least %v", took, want)
	}
}
