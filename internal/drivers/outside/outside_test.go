package outside

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

const secret = "s3cret"

func rules(most int) Rules {
	return Rules{Agent: "Kontor/test", PerSecond: rate.Inf, Timeout: time.Minute, Most: most}
}

// An answer is read up to the limit; with a status that is no 200 the driver
// decides, however long or broken the data is.
func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "Kontor/test" || r.Header.Get("Authorization") != secret {
			t.Errorf("headers %v", r.Header)
		}
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusNotFound)
		}
		io.WriteString(w, "12345")
	}))
	defer srv.Close()
	header := http.Header{"Authorization": {secret}}

	data, status, err := New(nil, rules(5)).Get(t.Context(), srv.URL, header)
	if err != nil || status != http.StatusOK || string(data) != "12345" {
		t.Errorf("%q %d %v", data, status, err)
	}
	if _, _, err := New(nil, rules(4)).Get(t.Context(), srv.URL, header); !errors.Is(err, ErrTooLong) {
		t.Errorf("over the limit: %v", err)
	}
	if _, status, err := New(nil, rules(4)).Get(t.Context(), srv.URL+"/gone", header); err != nil || status != http.StatusNotFound {
		t.Errorf("not found: %d %v", status, err)
	}
}

// What is on the way must not reach another host, nor go in the clear.
func TestRedirects(t *testing.T) {
	var asked []string
	var to string
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		asked = append(asked, req.URL.String())
		if len(asked) > 1 && !strings.HasSuffix(to, "/loop") {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}}, nil
		}
		return &http.Response{StatusCode: http.StatusTemporaryRedirect, Body: http.NoBody, Header: http.Header{"Location": {to}}}, nil
	})}
	for next, want := range map[string]int{
		"https://a.example/x":    2,
		"https://A.example/x":    2,
		"http://a.example/x":     1,
		"https://b.example/x":    1,
		"https://a.example:8/x":  1,
		"https://a.example/loop": 1 + maxRedirects,
	} {
		to, asked = next, nil
		_, _, err := New(client, rules(9)).Post(t.Context(), "https://a.example/", url.Values{"key": {secret}})
		if len(asked) != want || (err == nil) != (want == 2) {
			t.Errorf("%s: asked %q, %v", next, asked, err)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// A redirect is a request like any other.
func TestRedirectKeepsPace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/x", http.StatusFound)
		}
	}))
	defer srv.Close()
	slow := rules(9)
	slow.PerSecond = 5
	start := time.Now()
	if _, _, err := New(nil, slow).Get(t.Context(), srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 150*time.Millisecond {
		t.Errorf("two requests in %v", took)
	}
}

// A redirect nobody can read is quoted by net/http, and may repeat the address.
func TestBrokenRedirect(t *testing.T) {
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Body: http.NoBody, Header: http.Header{"Location": {"https://a b/?key=" + secret}}}, nil
	})}
	if _, _, err := New(client, rules(9)).Get(t.Context(), "https://a.example/", nil); !errors.Is(err, errRedirect) || strings.Contains(err.Error(), secret) {
		t.Errorf("%v", err)
	}
}

// The address may hold a key.
func TestErrorsHideAddress(t *testing.T) {
	srv := httptest.NewServer(nil)
	srv.Close()
	for _, address := range []string{srv.URL + "?key=" + secret, "http://a b?key=" + secret, "https://%zz/" + secret} {
		if _, _, err := New(nil, rules(9)).Get(t.Context(), address, nil); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%v", err)
		}
	}
}

// A driver may read the headers; of a refused redirect it learns the status.
func TestFetch(t *testing.T) {
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		header := http.Header{"Location": {"https://b.example/"}}
		return &http.Response{StatusCode: http.StatusFound, Body: http.NoBody, Header: header}, nil
	})}
	_, status, header, err := New(client, rules(9)).Fetch(t.Context(), "https://a.example/")
	if !errors.Is(err, errRedirect) || status != http.StatusFound || header.Get("Location") == "" {
		t.Errorf("%d %v %v", status, header, err)
	}
}

// A 301, 302 or 303 turns a POST into a GET without the form.
func TestRedirectKeepsForm(t *testing.T) {
	for status, want := range map[int]int{
		http.StatusMovedPermanently: 1, http.StatusFound: 1, http.StatusSeeOther: 1,
		http.StatusTemporaryRedirect: 2, http.StatusPermanentRedirect: 2,
	} {
		asked := 0
		client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			asked++
			if asked > 1 {
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
			}
			return &http.Response{StatusCode: status, Body: http.NoBody, Header: http.Header{"Location": {"/x"}}}, nil
		})}
		_, _, err := New(client, rules(9)).Post(t.Context(), "https://a.example/", url.Values{"key": {secret}})
		if asked != want || (err == nil) != (want == 2) {
			t.Errorf("%d: asked %d times, %v", status, asked, err)
		}
	}
}

// A redirect that is taken but finds no time left to keep the pace is no
// answer: it has no status, else a driver takes it for a refusal.
func TestRedirectOutOfTime(t *testing.T) {
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Body: http.NoBody, Header: http.Header{"Location": {"/x"}}}, nil
	})}
	slow := rules(9)
	slow.PerSecond = rate.Every(time.Hour)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, status, _, err := New(client, slow).Fetch(ctx, "https://a.example/"); err == nil || status != 0 {
		t.Errorf("status %d, %v", status, err)
	}
}
