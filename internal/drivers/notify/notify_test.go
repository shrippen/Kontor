package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

const key = "s3cretkey"

// target is a client of a server of the test, without waiting.
func target(t *testing.T, path string, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	c, err := New(srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	return c
}

func TestSend(t *testing.T) {
	apprise := map[string]string{"title": "New", "body": "Open Sea", "type": "info"}
	webhook := map[string]string{"title": "New", "text": "Open Sea"}
	for path, want := range map[string]map[string]string{
		"/notify/" + key:          apprise,
		"/apprise/notify/key/":    apprise,
		"/hooks/" + key:           webhook,
		"/notify":                 webhook,
		"/notify/a/" + key:        webhook,
		"/hooks?token=" + key:     webhook,
		"/api/webhook/" + key:     webhook,
		"/notify/" + key + "?a=1": apprise,
	} {
		var got map[string]string
		c := target(t, path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("%s %s", r.Method, r.Header.Get("Content-Type"))
			}
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusAccepted)
		})

		if err := c.Send(context.Background(), "New", "Open Sea"); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
}

// What a server answers is in no error: it may repeat any part of the
// address, in any encoding.
func TestSendRefused(t *testing.T) {
	for _, path := range []string{"/notify/" + key, "/bot1:" + key + "/sendMessage?chat_id=5", "/hook?token=" + key + "%2F1"} {
		c := target(t, path, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Cannot POST "+r.URL.String(), http.StatusNotFound)
		})
		err := c.Send(context.Background(), "New", "Open Sea")
		if err == nil || err.Error() != "send notification: answered 404" || errors.Is(err, ErrUnsure) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// Unsure is what may have come: Apprise answers 424 if one of several
// targets failed, and a server may deliver and break then. An Apprise key without targets answers 204, and nothing
// went anywhere.
func TestSendUnsure(t *testing.T) {
	for _, c := range []struct {
		path         string
		status       int
		fail, unsure bool
	}{
		{"/notify/" + key, http.StatusFailedDependency, true, true},
		{"/hooks/" + key, http.StatusGatewayTimeout, true, true},
		{"/hooks/" + key, http.StatusBadGateway, true, true},
		{"/hooks/" + key, http.StatusInternalServerError, true, true},
		{"/hooks/" + key, http.StatusServiceUnavailable, true, false},
		{"/notify/" + key, http.StatusNoContent, true, false},
		{"/hooks/" + key, http.StatusNoContent, false, false},
	} {
		client := target(t, c.path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(c.status) })
		err := client.Send(context.Background(), "New", "Open Sea")
		if (err != nil) != c.fail || errors.Is(err, ErrUnsure) != c.unsure {
			t.Errorf("%s, %d: %v", c.path, c.status, err)
		}
	}
}

func TestSendRedirect(t *testing.T) {
	for _, location := range []string{"/elsewhere", "http://[" + key} {
		asked := 0
		c := target(t, "/hooks/"+key, func(w http.ResponseWriter, r *http.Request) {
			asked++
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

		err := c.Send(context.Background(), "New", "Open Sea")
		if err == nil || strings.Contains(err.Error(), key) || asked != 1 {
			t.Errorf("%s: asked %d times: %v", location, asked, err)
		}
	}
}

// No failure of the request itself names the address.
func TestSendFailed(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c, err := New(gone.URL+"/notify/"+key, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(context.Background(), "New", "Open Sea"); err == nil || strings.Contains(err.Error(), key) || errors.Is(err, ErrUnsure) {
		t.Errorf("no server: %v", err)
	}

	release := make(chan struct{})
	slow := target(t, "/hooks/"+key, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) }) // before the server closes
	slow.http.Timeout = 200 * time.Millisecond
	if err := slow.Send(context.Background(), "New", "Open Sea"); !errors.Is(err, ErrUnsure) || !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), key) {
		t.Errorf("timeout: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := slow.Send(ctx, "New", "Open Sea"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestNew(t *testing.T) {
	for _, address := range []string{"", key, "ftp://host/" + key, "apprise://" + key, "http:///notify/" + key, "http://[" + key} {
		if _, err := New(address, nil); !errors.Is(err, errAddress) || strings.Contains(err.Error(), key) {
			t.Errorf("%q: %v", address, err)
		}
	}

	own := &http.Client{}
	c, err := New("https://host/notify/"+key, own)
	if err != nil {
		t.Fatal(err)
	}
	if c.http.Timeout != timeout || c.limiter.Limit() != perSecond || c.limiter.Burst() != 1 || own.Timeout != 0 || own.CheckRedirect != nil {
		t.Errorf("timeout %v, limit %v, caller's %v", c.http.Timeout, c.limiter.Limit(), own.Timeout)
	}
}
