package lyrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	wrtag "go.senan.xyz/wrtag/lyrics"
	"golang.org/x/time/rate"

	"kontor/internal/model"
)

// redirect sends every request to the test server: wrtag's addresses are
// fixed.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// fake answers by path, and counts the requests.
type fake struct {
	mu     sync.Mutex
	paths  []string
	status int
	bodies map[string]string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.URL.Path)
	body, ok := f.bodies[r.URL.Path]
	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.Write([]byte(body))
	}
}

// client asks the fake, without waiting between requests.
func client(t *testing.T, f *fake) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := New(&http.Client{Transport: redirect{to}})
	for _, source := range c.sources {
		unpaced(source)
	}
	return c
}

func unpaced(source wrtag.Source) {
	free := rate.NewLimiter(rate.Inf, 1)
	switch s := source.(type) {
	case *wrtag.LRCLib:
		s.Limiter = free
	case *wrtag.LRCRed:
		s.Limiter = free
	case *wrtag.Lrcmux:
		s.Limiter = free
	case *wrtag.Unison:
		s.Limiter = free
	case *wrtag.Genius:
		s.Limiter = free
	case *wrtag.Musixmatch:
		s.Limiter = free
	}
}

var song = model.LyricQuery{Artist: "Ann", Title: "Fog", Album: "Sea", Length: 215 * time.Second}

// all is what each source of an order has.
func all(t *testing.T, run *Run) (out []model.Lyric) {
	t.Helper()
	if err := run.Each(context.Background(), song, func(l model.Lyric) bool { out = append(out, l); return false }); err != nil {
		t.Fatal(err)
	}
	return out
}

const lrclibBody = `{"albumName":"Sea","duration":216,"syncedLyrics":"[00:01.00] hi","plainLyrics":"hi"}`

// LRCLIB's answer names album and length, which wrtag's client leaves out;
// the others name neither.
func TestEach(t *testing.T) {
	f := &fake{bodies: map[string]string{"/api/get": lrclibBody, "/lyrics": `{"data":{"format":"plain","lyrics":"ho"}}`}}
	got := all(t, client(t, f).Start([]model.LyricSource{model.SourceUnison, model.SourceLRCLIB}))
	want := []model.Lyric{
		{Source: model.SourceUnison, Text: "ho"},
		{Source: model.SourceLRCLIB, Text: "[00:01.00] hi", Album: "Sea", Length: 216 * time.Second},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

// see can end the round: the rest is not asked.
func TestEachEnough(t *testing.T) {
	f := &fake{bodies: map[string]string{"/api/get": lrclibBody}}
	err := client(t, f).Start(model.LyricSources).Each(context.Background(), song, func(model.Lyric) bool { return true })
	if err != nil || len(f.paths) != 1 {
		t.Errorf("%v %v", f.paths, err)
	}
}

// A source that fails is named and not asked again in the run; the others are.
func TestEachDown(t *testing.T) {
	f := &fake{status: http.StatusInternalServerError}
	run := client(t, f).Start([]model.LyricSource{model.SourceLRCLIB, model.SourceUnison})
	all(t, run)
	all(t, run)
	if len(f.paths) != 2 {
		t.Errorf("asked %v", f.paths)
	}
	if !slices.Equal(run.Down(), []model.LyricSource{model.SourceLRCLIB, model.SourceUnison}) {
		t.Errorf("down %v", run.Down())
	}
}

func TestEachCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := client(t, &fake{}).Start(model.LyricSources).Each(ctx, song, func(model.Lyric) bool { return false })
	if err == nil {
		t.Error("a cancel is lost")
	}
}

// memory keeps answers in a map.
type memory map[string]string

func (m memory) Answered(_ context.Context, service, request string, into any, ask func() (bool, error)) (bool, error) {
	if answer, ok := m[service+request]; ok {
		if answer == "" {
			return false, nil
		}
		return true, json.Unmarshal([]byte(answer), into)
	}

	found, err := ask()
	if err != nil {
		return found, err
	}
	var data []byte
	if found {
		data, err = json.Marshal(into)
	}
	m[service+request] = string(data)
	return found, err
}

// A text and "nothing there" are kept; a failure is not (A-14).
func TestKept(t *testing.T) {
	f := &fake{bodies: map[string]string{"/api/get": lrclibBody}}
	c := client(t, f)
	kept := memory{}
	c.Remember(kept)
	order := []model.LyricSource{model.SourceLRCLIB, model.SourceUnison}

	first := all(t, c.Start(order))
	second := all(t, c.Start(order))
	if len(f.paths) != 2 || !slices.Equal(first, second) {
		t.Errorf("asked %v, got %v then %v", f.paths, first, second)
	}

	f.status = http.StatusBadGateway
	clear(kept)
	all(t, c.Start(order))
	if len(kept) != 0 {
		t.Errorf("kept a failure: %v", kept)
	}
}

// Only sources that name album and length can be sure.
func TestNaming(t *testing.T) {
	if got := Naming(model.LyricSources); !slices.Equal(got, []model.LyricSource{model.SourceLRCLIB}) {
		t.Errorf("%v", got)
	}
}

// REVIEW.md: at most one request per second, and an end to each.
func TestNewLimits(t *testing.T) {
	for name, source := range New(nil).sources {
		var limit rate.Limit
		var timeout time.Duration
		switch s := source.(type) {
		case *wrtag.LRCLib:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		case *wrtag.LRCRed:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		case *wrtag.Lrcmux:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		case *wrtag.Unison:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		case *wrtag.Genius:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		case *wrtag.Musixmatch:
			limit, timeout = s.Limiter.Limit(), s.HTTPClient.Timeout
		}
		if limit != rate.Every(time.Second) || timeout != 10*time.Second {
			t.Errorf("%s: limit %v, timeout %v", name, limit, timeout)
		}
	}
}

func TestAsks(t *testing.T) {
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	to, _ := url.Parse(srv.URL)
	all(t, New(&http.Client{Transport: redirect{to}}).Start([]model.LyricSource{model.SourceLRCLIB}))
	if want := "artist_name=Ann&duration=215&track_name=Fog"; !strings.Contains(asked, want) {
		t.Errorf("asked %s", asked)
	}
}
