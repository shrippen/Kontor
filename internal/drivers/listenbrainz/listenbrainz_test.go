package listenbrainz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

type answer struct {
	status int
	body   string
	asked  []*http.Request
}

func (a *answer) RoundTrip(req *http.Request) (*http.Response, error) {
	a.asked = append(a.asked, req)
	return &http.Response{StatusCode: a.status, Body: io.NopCloser(strings.NewReader(a.body)), Header: http.Header{}}, nil
}

func client(a *answer) *Client {
	c := New(&http.Client{Transport: a}, "1.0")
	c.service.Pace(rate.NewLimiter(rate.Inf, 1))
	return c
}

var ann = model.Artist{ID: "self", Name: "Ann"}

// The closest first, without the artist itself and without lines that name nobody.
func TestSimilar(t *testing.T) {
	a := &answer{status: 200, body: `[{"artist_mbid":"2","name":"Bo","score":5},{"artist_mbid":"1","name":"Cy","score":9},
		{"artist_mbid":"self","name":"Ann","score":99},{"artist_mbid":"","name":"X","score":1},{"artist_mbid":"3","score":1}]`}
	got, err := client(a).Similar(context.Background(), ann)
	if want := []model.Artist{{ID: "1", Name: "Cy"}, {ID: "2", Name: "Bo"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	q := a.asked[0].URL.Query()
	if a.asked[0].URL.Host != "labs.api.listenbrainz.org" || q.Get("artist_mbids") != "self" || q.Get("algorithm") != algorithm ||
		a.asked[0].UserAgent() != "kontor/1.0" {
		t.Error(a.asked[0].URL, a.asked[0].UserAgent())
	}
}

func TestSimilarFails(t *testing.T) {
	for name, a := range map[string]*answer{
		"status":   {status: 500},
		"busy":     {status: 429},
		"not JSON": {status: 200, body: `<html>`},
		"no list":  {status: 200, body: `{"error":"gone"}`},
		"too long": {status: 200, body: strings.Repeat(" ", maxAnswer+1)},
	} {
		got, err := client(a).Similar(context.Background(), ann)
		if err == nil || got != nil || (name == "busy") != errors.Is(err, model.ErrTooMany) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if got, err := client(&answer{status: 200, body: `[]`}).Similar(context.Background(), ann); err != nil || got != nil {
		t.Error("none:", got, err)
	}
}

func TestLimit(t *testing.T) {
	if pace, end := New(nil, "1").service.Limits(); pace != perSecond || end != timeout {
		t.Error(pace, end)
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	if _, err := client(&answer{status: http.StatusTooManyRequests}).Similar(context.Background(), ann); err == nil || err.Error() != "listenbrainz: too many requests" {
		t.Error(err)
	}
}
