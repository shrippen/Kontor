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
	c.limiter.SetLimit(rate.Inf)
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
		if err == nil || got != nil || (name == "quota") != errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// Under Deezer's 50 requests in 5 seconds.
func TestLimit(t *testing.T) {
	if c := New(nil, "1"); c.limiter.Limit()*5 >= 50 || c.client.Timeout != timeout {
		t.Error(c.limiter.Limit(), c.client.Timeout)
	}
}
