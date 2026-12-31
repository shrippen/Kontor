package acoustid

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

const (
	secret     = "s3cretkey"
	userSecret = "s3cretuser"
)

const (
	first  = "11111111-1111-1111-1111-111111111111"
	second = "22222222-2222-2222-2222-222222222222"
	third  = "33333333-3333-3333-3333-333333333333"
)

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
	return New(&http.Client{Transport: redirect{to}}, secret, userSecret), srv
}

func lookup(c *Client) (model.Heard, error) {
	return c.Lookup(context.Background(), "AQAD", 215600*time.Millisecond)
}

// The request is a POST with everything in its body; a release counts once,
// with its best score; an unlike result and a strange ID do not.
func TestLookup(t *testing.T) {
	var sent url.Values
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/lookup" || r.URL.RawQuery != "" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		sent = r.PostForm
		w.Write([]byte(`{"status":"ok","results":[
			{"score":0.9,"recordings":[{"id":"` + first + `","releases":[{"id":"` + second + `"},{"id":"../x"}]}]},
			{"score":0.95,"recordings":[{"id":"` + first + `","releases":[{"id":"` + second + `"},{"id":"` + first + `"}]}]},
			{"score":0.3,"recordings":[{"id":"` + third + `","releases":[{"id":"` + third + `"}]}]}]}`))
	})
	got, err := lookup(c)
	if err != nil {
		t.Fatal(err)
	}

	want := model.Heard{Releases: []model.HeardRelease{{ID: first, Score: 0.95}, {ID: second, Score: 0.95}},
		Recordings: []string{first}} // that of the unlike result does not count
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	form := url.Values{"client": {secret}, "user": {userSecret}, "duration": {"216"}, "fingerprint": {"AQAD"}, "meta": {"recordings releases"}}
	if !reflect.DeepEqual(sent, form) {
		t.Errorf("sent %v", sent)
	}
}

// Only the number of an error is passed on, never its text or the key.
func TestLookupFail(t *testing.T) {
	tests := []struct {
		name, body, want string
		status           int
	}{
		{"key", `{"status":"error","error":{"code":4,"message":"invalid API key ` + secret + userSecret + `"}}`, "error 4", 400},
		{"no user", `{"status":"error","error":{"code":21,"message":"user_key_required"}}`, "error 21", 400},
		{"busy", `{"status":"error","error":{"code":14,"message":"slow down"}}`, "too many requests", 429},
		{"gone", secret, "status 503", 503},
		{"garbage", secret, "unreadable answer", 200},
		{"no status", `{}`, "no success", 200},
		{"endless", strings.Repeat(" ", maxAnswer+1), "bytes", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := server(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			})
			_, err := lookup(c)
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "slow down") {
				t.Errorf("err %v, want %q", err, tt.want)
			}
		})
	}
}

// A key that is refused is told apart; what is wrong with one file is no
// error: it is not known.
func TestLookupCodes(t *testing.T) {
	for code, want := range map[int]error{3: nil, 4: model.ErrKeyRefused, 6: model.ErrKeyRefused, 8: nil, 21: model.ErrKeyRefused} {
		c, _ := server(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"status":"error","error":{"code":%d}}`, code)
		})
		if _, err := lookup(c); !errors.Is(err, want) {
			t.Errorf("error %d: %v, want %v", code, err, want)
		}
	}
}

// Too many requests are told by the status or by AcoustID's number.
func TestLookupBusy(t *testing.T) {
	for _, tt := range []struct {
		status int
		body   string
	}{{http.StatusTooManyRequests, ""}, {http.StatusTooManyRequests, `{"status":"error","error":{"code":14}}`}, {http.StatusBadRequest, `{"status":"error","error":{"code":14}}`}} {
		c, _ := server(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tt.status)
			w.Write([]byte(tt.body))
		})
		if _, err := lookup(c); !errors.Is(err, model.ErrTooMany) {
			t.Errorf("%d %s: %v", tt.status, tt.body, err)
		}
	}
}

func TestLookupDown(t *testing.T) {
	c, srv := server(t, func(http.ResponseWriter, *http.Request) {})
	srv.Close()
	if _, err := lookup(c); err == nil || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "/v2/") {
		t.Errorf("err %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Lookup(ctx, "AQAD", time.Second); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
}

// Identify asks for names, and lists the results that are alike enough with
// their recordings, the most alike first.
func TestIdentify(t *testing.T) {
	var sent url.Values
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		sent = r.PostForm
		w.Write([]byte(`{"status":"ok","results":[
			{"score":0.85,"recordings":[{"id":"` + second + `"},{"id":"../x","title":"No"}]},
			{"score":0.97,"recordings":[{"id":"` + first + `","title":"Fog","duration":215,"artists":[{"id":"x","name":"Ann"},{"name":"Bo"}],
				"releasegroups":[{"id":"x","type":"Album","secondarytypes":["Live"]},{"id":"y","type":"Single"}]}]},
			{"score":0.5,"recordings":[{"id":"` + third + `","title":"Unlike"}]}]}`))
	})
	got, err := c.Identify(context.Background(), "AQAD", 215*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	want := []model.SoundHit{
		{Score: 0.97, Recordings: []model.SoundRecording{{ID: first, Title: "Fog", Artists: []string{"Ann", "Bo"},
			Groups: [][]string{{"Live"}, nil}}}},
		{Score: 0.85, Recordings: []model.SoundRecording{{ID: second}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if sent.Get("meta") != "recordings releasegroups" || sent.Get("fingerprint") != "AQAD" || len(sent) != 5 {
		t.Errorf("sent %v", sent)
	}
}

// A refused key is told apart; a file AcoustID cannot take, or whose answer is
// too long, has no hits.
func TestIdentifyFail(t *testing.T) {
	answers := map[string]error{
		strings.Repeat(" ", maxAnswer+1):        nil,
		`{"status":"error","error":{"code":4}}`: model.ErrKeyRefused,
		`{"status":"error","error":{"code":3}}`: nil,
	}
	for body, want := range answers {
		c, _ := server(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) })
		if hits, err := c.Identify(context.Background(), "AQAD", time.Minute); len(hits) != 0 || !errors.Is(err, want) {
			t.Errorf("%.60s: %v %v", body, hits, err)
		}
	}
}

// recording answers with a redirect once and notes whom it was asked.
type recording struct{ hosts []string }

func (r *recording) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hosts = append(r.hosts, req.URL.Host)
	if len(r.hosts) > 1 {
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
	}
	return &http.Response{StatusCode: http.StatusTemporaryRedirect, Body: http.NoBody, Header: http.Header{"Location": {"https://elsewhere.example/"}}}, nil
}

// A 307 sends the body again, and that holds both keys.
func TestNoForeignRedirect(t *testing.T) {
	asked := &recording{}
	_, err := lookup(New(&http.Client{Transport: asked}, secret, userSecret))
	if err == nil || len(asked.hosts) != 1 {
		t.Errorf("asked %q: %v", asked.hosts, err)
	}
}
