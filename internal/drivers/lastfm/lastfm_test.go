package lastfm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

const secret = "s3cretkey"

// redirect sends every request to the test server.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// server is a client of a test server with the handler.
func server(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(&http.Client{Transport: redirect{to}}, secret), srv
}

// answering answers every request with the status and body.
func answering(t *testing.T, status int, body string) *Client {
	t.Helper()
	c, _ := server(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	})
	return c
}

func TestGenres(t *testing.T) {
	tests := []struct {
		name, body string
		want       []string
	}{
		{"list", `{"toptags":{"tag":[{"count":100,"name":"Pop Punk"},{"count":50,"name":"rock"}]}}`, []string{"Pop Punk", "Rock"}},
		{"one object", `{"toptags":{"tag":{"count":100,"name":"rock"}}}`, []string{"Rock"}},
		{"count as text", `{"toptags":{"tag":[{"count":"100","name":"rock"},{"count":"9","name":"pop"}]}}`, []string{"Rock"}},
		{"no genres", `{"toptags":{"tag":[{"count":100,"name":"seen live"},{"count":90,"name":"90s"}]}}`, nil},
		{"weight", `{"toptags":{"tag":[{"count":10,"name":"rock"},{"count":9,"name":"pop"}]}}`, []string{"Rock"}},
		{"five by weight", `{"toptags":{"tag":[{"count":20,"name":"rock"},{"count":90,"name":"pop"},{"count":80,"name":"jazz"},
			{"count":70,"name":"blues"},{"count":60,"name":"soul"},{"count":50,"name":"funk"}]}}`, []string{"Pop", "Jazz", "Blues", "Soul", "Funk"}},
		{"spelling", `{"toptags":{"tag":[{"count":100,"name":"HIP-HOP"},{"count":90,"name":"hip hop"},{"count":80,"name":"lo fi"},
			{"count":70,"name":"r&b"},{"count":60,"name":"pop-punk"}]}}`, []string{"Hip Hop", "Lo-Fi", "R&B", "Pop Punk"}},
		{"none", `{"toptags":{"tag":[]}}`, nil},
		{"unknown", `{"error":6,"message":"Album not found"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := answering(t, 200, tt.body).Album(context.Background(), "a", "b")
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestGenresFail(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   error // nil: any
	}{
		{"wrong key", 403, `{"error":10,"message":"Invalid API key"}`, model.ErrKeyRefused},
		{"suspended key", 200, `{"error":26,"message":"Suspended API key"}`, model.ErrKeyRefused},
		{"too many", 429, `{"error":29,"message":"Rate limit exceeded"}`, model.ErrTooMany},
		{"other", 200, `{"error":8,"message":"Operation failed ` + secret + `x"}`, nil},
		{"broken", 500, ``, nil},
		{"no JSON", 200, `<html>`, nil},
		{"too long", 200, strings.Repeat(" ", maxAnswer+1), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := answering(t, tt.status, tt.body).Artist(context.Background(), "a")
			if err == nil || got != nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("got %q, %v", got, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error tells the key: %v", err)
			}
		})
	}
}

// What Kontor asks, and as whom.
func TestAsks(t *testing.T) {
	var asked, agents []string
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		asked, agents = append(asked, r.URL.Path+"?"+r.URL.Query().Encode()), append(agents, r.UserAgent())
		w.Write([]byte(`{}`))
	})
	c.ask.Pace(rate.NewLimiter(rate.Inf, 1))
	if _, err := c.Album(context.Background(), "Some Artist", "Some Album"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Artist(context.Background(), "Some Artist"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"/2.0/?album=Some+Album&api_key=s3cretkey&artist=Some+Artist&autocorrect=1&format=json&method=album.gettoptags",
		"/2.0/?api_key=s3cretkey&artist=Some+Artist&autocorrect=1&format=json&method=artist.gettoptags",
	}
	if !slices.Equal(asked, want) || !slices.Equal(agents, []string{"Kontor", "Kontor"}) {
		t.Errorf("asked %q as %q", asked, agents)
	}
}

// net/http quotes the address, with the key, in its errors.
func TestErrorHidesKey(t *testing.T) {
	hang := make(chan struct{})
	slow, _ := server(t, func(http.ResponseWriter, *http.Request) { <-hang })
	t.Cleanup(func() { close(hang) }) // before the server closes

	gone, srv := server(t, func(http.ResponseWriter, *http.Request) {})
	srv.Close()

	for name, c := range map[string]*Client{"timeout": slow, "no connection": gone} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := c.Album(ctx, "a", "b")
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "api_key") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCancelled(t *testing.T) {
	c := answering(t, 200, `{}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Album(ctx, "a", "b"); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
}

// At most one request per second, and an end to each.
func TestNewLimits(t *testing.T) {
	if pace, end := New(nil, secret).ask.Limits(); pace != rate.Every(time.Second) || end != 10*time.Second {
		t.Errorf("pace %v, timeout %v", pace, end)
	}
}

// recording answers with a redirect once and notes whom it was asked.
type recording struct{ hosts []string }

func (r *recording) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hosts = append(r.hosts, req.URL.Host)
	if len(r.hosts) > 1 {
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
	}
	return &http.Response{StatusCode: http.StatusFound, Body: http.NoBody, Header: http.Header{"Location": {"https://elsewhere.example/"}}}, nil
}

// A redirect would take the key along in the Referer.
func TestNoForeignRedirect(t *testing.T) {
	asked := &recording{}
	_, err := New(&http.Client{Transport: asked}, secret).Artist(context.Background(), "a")
	if err == nil || len(asked.hosts) != 1 || strings.Contains(err.Error(), secret) {
		t.Errorf("asked %q: %v", asked.hosts, err)
	}
}

// An account without the paid plan is told apart from a wrong key (error 33).
func TestProRequired(t *testing.T) {
	body := `{"error":33,"message":"Pro Required - The owner of this API key must have an active Pro subscription to call this method"}`
	c := answering(t, http.StatusForbidden, body)
	var heard int
	c.OnPro(func() { heard++ })

	_, genres := c.Artist(context.Background(), "a")
	_, similar := c.Similar(context.Background(), model.Artist{Name: "a"})
	for _, err := range []error{genres, similar} {
		if !errors.Is(err, model.ErrProRequired) || !errors.Is(err, model.ErrKeyRefused) {
			t.Error(err)
		}
	}
	if heard != 2 {
		t.Errorf("heard %d times", heard)
	}

	if _, err := answering(t, http.StatusForbidden, `{"error":10}`).Artist(context.Background(), "a"); errors.Is(err, model.ErrProRequired) {
		t.Error("a wrong key asks for Pro:", err)
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	if _, err := answering(t, 429, `{"error":29}`).Artist(context.Background(), "a"); err == nil || err.Error() != "last.fm artist.gettoptags: too many requests" {
		t.Error(err)
	}
}
