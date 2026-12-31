package deezer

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

// server answers by path, always with status 200, as Deezer reports errors.
type server struct {
	at    map[string]string
	asked []string
}

func (s *server) RoundTrip(req *http.Request) (*http.Response, error) {
	s.asked = append(s.asked, req.URL.Host+req.URL.Path+" "+req.URL.Query().Get("q"))
	status, body := http.StatusOK, s.at[req.URL.Path]
	if body == "" {
		status = http.StatusBadGateway
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func client(s *server) *Client {
	c := New(&http.Client{Transport: s}, "1.0")
	c.Pace(rate.NewLimiter(rate.Inf, 1))
	return c
}

var ann = model.Artist{ID: "x", Name: "Ann & Bo"}

func TestSimilar(t *testing.T) {
	s := &server{at: map[string]string{
		"/search/artist":    `{"data":[{"id":7,"name":"ANN & BO"},{"id":8,"name":"Ann and Bo's"}]}`,
		"/artist/7/related": `{"data":[{"id":1,"name":"Cy","nb_fan":3},{"id":2,"name":""},{"id":3,"name":"Di"}]}`,
	}}
	got, err := client(s).Similar(context.Background(), ann)
	if want := []model.Artist{{Name: "Cy"}, {Name: "Di"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if want := []string{"api.deezer.com/search/artist Ann & Bo", "api.deezer.com/artist/7/related "}; !slices.Equal(s.asked, want) {
		t.Errorf("%q", s.asked)
	}
}

// A name no or several artists have gives none; nothing more is asked.
func TestSimilarUnclear(t *testing.T) {
	for _, body := range []string{`{"data":[]}`, `{"data":[{"id":1,"name":"Other"}]}`,
		`{"data":[{"id":1,"name":"Ann & Bo"},{"id":2,"name":"ann & bo"}]}`} {
		s := &server{at: map[string]string{"/search/artist": body}}
		if got, err := client(s).Similar(context.Background(), ann); err != nil || got != nil || len(s.asked) != 1 {
			t.Errorf("%s: %v %v %d", body, got, err, len(s.asked))
		}
	}
}

// Deezer lists known artists again and again, empty or with a handful of fans:
// the one with by far the most is meant.
func TestSimilarNamesakes(t *testing.T) {
	for body, asked := range map[string]int{
		`{"data":[{"id":1,"name":"Ann & Bo","nb_fan":54},{"id":7,"name":"Ann & Bo","nb_fan":346026},{"id":2,"name":"Ann & Bo","nb_fan":0}]}`: 2,
		`{"data":[{"id":7,"name":"Ann & Bo","nb_fan":9000},{"id":2,"name":"Ann & Bo","nb_fan":400}]}`:                                        1,
		`{"data":[{"id":7,"name":"Ann & Bo","nb_fan":90},{"id":2,"name":"Ann & Bo","nb_fan":0}]}`:                                            1,
	} {
		s := &server{at: map[string]string{"/search/artist": body, "/artist/7/related": `{"data":[{"id":1,"name":"Cy"}]}`}}
		got, err := client(s).Similar(context.Background(), ann)
		if err != nil || len(s.asked) != asked || len(got) != asked-1 {
			t.Errorf("%s: %v %v %d", body, got, err, len(s.asked))
		}
	}
}

func TestSimilarFails(t *testing.T) {
	for name, body := range map[string]string{
		"quota":    `{"error":{"type":"Exception","code":4}}`,
		"error":    `{"error":{"code":800}}`,
		"no data":  `{}`,
		"not JSON": `<html>`,
		"too long": `{"data":[` + strings.Repeat(" ", maxAnswer) + `]}`,
		"status":   "",
	} {
		got, err := client(&server{at: map[string]string{"/search/artist": body}}).Similar(context.Background(), ann)
		if err == nil || got != nil || (name == "quota") != errors.Is(err, model.ErrTooMany) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// At most one request a second.
func TestLimit(t *testing.T) {
	if pace, end := New(nil, "1").service.Limits(); pace != 1 || end != timeout {
		t.Error(pace, end)
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	quota := &server{at: map[string]string{"/search/artist": `{"error":{"code":4}}`}}
	if _, err := client(quota).Similar(context.Background(), ann); err == nil || err.Error() != "deezer search: too many requests" {
		t.Error(err)
	}
}
