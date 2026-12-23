package navidrome

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/model"
)

const password = "geheim-pw"

const (
	ok       = `{"subsonic-response":{"status":"ok","version":"1.16.1"}}`
	scanning = `{"subsonic-response":{"status":"ok","scanStatus":{"scanning":true}}}`
)

// server answers with handle and remembers every token and salt sent.
type server struct {
	*httptest.Server
	mu      sync.Mutex
	secrets []string
	salts   []string
}

func serve(t *testing.T, handle http.HandlerFunc) *server {
	t.Helper()
	s := &server{secrets: []string{password}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		s.mu.Lock()
		s.secrets = append(s.secrets, r.Form.Get("t"), r.Form.Get("s"))
		s.salts = append(s.salts, r.Form.Get("s"))
		s.mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func answer(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, text) }
}

func (s *server) clean(t *testing.T, err error) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, secret := range s.secrets {
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Errorf("secret in the error: %v", err)
		}
	}
	if strings.Contains(err.Error(), "rest/") {
		t.Errorf("address in the error: %v", err)
	}
}

func TestStartScan(t *testing.T) {
	var targets []string
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/music/rest/startScan" || r.URL.RawQuery != "" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		sum := md5.Sum([]byte(password + r.Form.Get("s")))
		if r.Form.Get("t") != hex.EncodeToString(sum[:]) || r.Form.Get("u") != "admin" || r.Form.Has("p") {
			t.Errorf("login: %v", r.Form)
		}
		if r.Form.Has("fullScan") || r.Form.Get("f") != "json" || r.Form.Get("c") != "kontor" || r.Form.Get("v") == "" {
			t.Errorf("form: %v", r.Form)
		}
		targets = r.Form["target"]
		io.WriteString(w, ok)
	})
	client := New(srv.URL+"/music/", "admin", password, 3)

	if err := client.StartScan(context.Background(), []string{"A/[2018] x & y", "B: c"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"3:A/[2018] x & y", "3:B: c"}; !slices.Equal(targets, want) {
		t.Errorf("targets %q", targets)
	}
	if err := client.StartScan(context.Background(), nil); err != nil || len(targets) != 0 {
		t.Errorf("all: %q %v", targets, err)
	}
	if srv.salts[0] == srv.salts[1] || srv.salts[0] == "" {
		t.Errorf("salts %q", srv.salts)
	}
}

func TestScanning(t *testing.T) {
	for text, want := range map[string]bool{ok: false, scanning: true} {
		srv := serve(t, answer(text))
		busy, err := New(srv.URL, "admin", password, 1).Scanning(context.Background())
		if err != nil || busy != want {
			t.Errorf("%s: %v %v", text, busy, err)
		}
	}
}

func TestFailures(t *testing.T) {
	// The server's text could quote anything: only the code counts.
	failed := func(code string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":`+code+`,"message":"`+r.Form.Get("t")+`"}}}`)
		}
	}
	for name, c := range map[string]struct {
		handle  http.HandlerFunc
		want    string
		refused bool
	}{
		"login":   {failed("40"), "wrong user or password", true},
		"admin":   {failed("50"), "no admin", true},
		"library": {failed("70"), "navidrome_library", true},
		"generic": {failed("0"), "inside Navidrome", false},
		"status":  {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }, "502", false},
		"no JSON": {answer("<html>"), "not Subsonic JSON", false},
		"empty":   {answer("{}"), "not Subsonic JSON", false},
		"broken redirect": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "http://[::1/?t="+r.Form.Get("t"))
			w.WriteHeader(http.StatusTemporaryRedirect)
		}, "request failed", false},
	} {
		srv := serve(t, c.handle)
		err := New(srv.URL, "admin", password, 1).StartScan(context.Background(), []string{"A"})
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) || errors.Is(err, ErrRefused) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
		srv.clean(t, err)
	}
}

func TestRedirects(t *testing.T) {
	other := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("followed to another host") })
	to := func(address string, status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/new" {
				io.WriteString(w, ok)
				return
			}
			http.Redirect(w, r, address, status)
		}
	}
	for name, c := range map[string]struct {
		handle   http.HandlerFunc
		followed bool
	}{
		"other host":      {to(other.URL+"/new", http.StatusTemporaryRedirect), false},
		"form lost":       {to("/new", http.StatusFound), false},
		"same host":       {to("/new", http.StatusTemporaryRedirect), true},
		"round and round": {to("/again", http.StatusTemporaryRedirect), false},
	} {
		srv := serve(t, c.handle)
		err := New(srv.URL, "admin", password, 1).StartScan(context.Background(), nil)
		if c.followed != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil {
			srv.clean(t, err)
			if !errors.Is(err, ErrRefused) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

func TestNoDowngrade(t *testing.T) {
	first := httptest.NewRequest(http.MethodPost, "https://navi/rest/startScan", nil)
	for address, followed := range map[string]bool{"https://navi/x": true, "http://navi/x": false} {
		next := httptest.NewRequest(http.MethodPost, address, nil)
		if err := checkRedirect(next, []*http.Request{first}); (err == nil) != followed {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestNetworkErrors(t *testing.T) {
	srv := serve(t, answer(ok))
	srv.Close()
	err := New(srv.URL, "admin", password, 1).StartScan(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatalf("closed: %v", err)
	}
	srv.clean(t, err)

	release := make(chan struct{})
	slow := serve(t, func(http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	client := New(slow.URL, "admin", password, 1)
	client.http.Timeout = 50 * time.Millisecond
	if err = client.StartScan(context.Background(), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout: %v", err)
	}
	slow.clean(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = client.StartScan(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	slow.clean(t, err)
}

func TestFavourites(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/getStarred2" {
			t.Error(r.URL.Path)
		}
		io.WriteString(w, `{"subsonic-response":{"status":"ok","starred2":{"artist":[{"id":"1","name":"Ann","musicBrainzId":"m1"},{"id":"2","name":"Bo"}],"album":[{"id":"3","name":"Fog","artist":"Cy"}],"song":[{"artist":"Di"}]}}}`)
	})
	got, err := New(s.URL, "ann", password, 1).Favourites(context.Background())
	if want := []model.Artist{{ID: "m1", Name: "Ann"}, {Name: "Bo"}, {Name: "Cy"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}
