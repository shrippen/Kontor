package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/model"
)

type notes []string

func (n *notes) Heard(name model.OutsideService, problem model.OutsideProblem, status int) {
	*n = append(*n, strings.TrimSpace(string(name)+" "+string(problem))+strings.Repeat("!", status/http.StatusInternalServerError))
}

type answering func(*http.Request) (*http.Response, error)

func (a answering) RoundTrip(r *http.Request) (*http.Response, error) { return a(r) }

// hostsWith are the hosts with this one service of the owner set up.
func hostsWith(name model.OutsideService, address string) map[string]model.OutsideService {
	var set outsideServices
	set.use(name, address)
	return hostsOf(&app{outside: &set})
}

// Each answer of a known host is heard by what it says of the service, not of
// what was asked; other hosts and called off requests are not.
func TestOverheard(t *testing.T) {
	var heard notes
	ears.Store(&ear{to: &heard, hosts: hostsWith(model.ServiceMusicBrainz, "http://mirror.lan:5000/ws/2/")})
	defer ears.Store(nil)

	status, failure := http.StatusOK, error(nil)
	transport := overheard{answering(func(*http.Request) (*http.Response, error) {
		if failure != nil {
			return nil, failure
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	ask := func(address string) {
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := transport.RoundTrip(req); err == nil {
			resp.Body.Close()
		}
	}

	ask("http://mirror.lan:5000/ws/2/release?query=secret")
	status = http.StatusNotFound
	ask("https://ia800.us.archive.org/x.jpg")
	status = http.StatusServiceUnavailable
	ask("https://api.audible.de/1.0/catalog")
	ask("https://elsewhere.example/")
	failure = &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
	ask("https://lrclib.net/api/get")
	failure = &net.DNSError{Name: "api.discogs.com"}
	ask("https://api.discogs.com/releases/1")
	failure = context.DeadlineExceeded
	ask("https://api.deezer.com/track/isrc:x")
	failure = context.Canceled
	ask("http://mirror.lan:5000/ws/2/")
	failure = errors.New("broken off")
	ask("https://api.acoustid.org/v2/lookup")

	want := notes{"musicbrainz", "coverart", "audible status!", "lyrics refused", "discogs host", "deezer timeout", "acoustid silent"}
	if !slices.Equal(heard, want) {
		t.Errorf("heard %q, want %q", heard, want)
	}
}

// The time limit of a client says so, whichever of its two ways cuts it short.
func TestOverheardTimeout(t *testing.T) {
	var heard notes
	stuck := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stuck }))
	defer server.Close()
	defer close(stuck)
	ears.Store(&ear{to: &heard, hosts: hostsWith(model.ServiceMusicBrainz, server.URL)})
	defer ears.Store(nil)

	client := http.Client{Transport: overheard{http.DefaultTransport}, Timeout: 5 * time.Millisecond}
	const tries = 50
	for range tries {
		if resp, err := client.Get(server.URL); err == nil {
			resp.Body.Close()
		}
	}
	for _, one := range heard {
		if one != "musicbrainz timeout" {
			t.Fatalf("heard %q", heard)
		}
	}
	if len(heard) != tries {
		t.Errorf("heard %d of %d", len(heard), tries)
	}
}

// Services of the owner may share a host.
func TestOutsideSharedHost(t *testing.T) {
	var set outsideServices
	set.use(model.ServiceNavidrome, "https://home.lan/navidrome")
	set.use(model.ServiceNotify, "https://home.lan/apprise/notify/key")
	e := ear{hosts: hostsOf(&app{outside: &set})}
	for address, want := range map[string]model.OutsideService{
		"https://home.lan/navidrome/rest/ping": model.ServiceNavidrome,
		"https://home.lan/apprise/notify/key":  model.ServiceNotify,
		"https://home.lan/navidromes":          "",
	} {
		at, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := e.name(at); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}
