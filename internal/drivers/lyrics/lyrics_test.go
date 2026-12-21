package lyrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// redirect sends every request to the test server: wrtag's address is
// fixed.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// server answers every request with the status and body, and keeps the
// last query.
func server(t *testing.T, status int, body string) (*Client, *url.Values) {
	t.Helper()
	asked := &url.Values{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = r.URL.Query()
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(&http.Client{Transport: redirect{to}}), asked
}

func TestFind(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantErr bool
	}{
		{"synced", 200, `{"syncedLyrics":"[00:01.00] hi","plainLyrics":"hi"}`, "[00:01.00] hi", false},
		{"plain only", 200, `{"plainLyrics":"hi\nthere"}`, "hi\nthere", false},
		{"no text", 200, `{"instrumental":true}`, "", false},
		{"unknown", 404, `{}`, "", false},
		{"broken", 500, ``, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := server(t, tt.status, tt.body)
			got, err := c.Find(context.Background(), "Some Artist", "Some Title", 215*time.Second)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

func TestFindAsks(t *testing.T) {
	c, asked := server(t, 200, `{"plainLyrics":"x"}`)
	if _, err := c.Find(context.Background(), "Some Artist", "Some Title", 215*time.Second); err != nil {
		t.Fatal(err)
	}
	want := "artist_name=Some+Artist&duration=215&track_name=Some+Title"
	if got := asked.Encode(); got != want {
		t.Errorf("asked %s, want %s", got, want)
	}
}

// REVIEW.md: at most one request per second, and an end to each.
func TestNewLimits(t *testing.T) {
	c := New(nil)
	if got := c.source.Limiter.Limit(); got != rate.Every(time.Second) {
		t.Errorf("limit %v, want one per second", got)
	}
	if got := c.source.HTTPClient.Timeout; got != 10*time.Second {
		t.Errorf("timeout %v, want 10s", got)
	}
}

func TestFindCancelled(t *testing.T) {
	c, _ := server(t, 200, `{}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Find(ctx, "a", "b", 0); err == nil || strings.Contains(err.Error(), "not found") {
		t.Errorf("err %v", err)
	}
}
