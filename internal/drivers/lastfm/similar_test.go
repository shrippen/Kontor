package lastfm

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
)

var ann = model.Artist{ID: "x", Name: "Ann"}

func TestSimilar(t *testing.T) {
	for body, want := range map[string][]model.Artist{
		`{"similarartists":{"artist":[{"name":"Bo","mbid":"1","match":"1"},{"name":"Cy"},{"name":""}]}}`: {{ID: "1", Name: "Bo"}, {Name: "Cy"}},
		`{"similarartists":{"artist":{"name":"Bo"}}}`:                                                    {{Name: "Bo"}},
		`{"similarartists":{"artist":[]}}`:                                                               nil,
		`{"error":6,"message":"Artist could not be found"}`:                                              nil,
	} {
		got, err := answering(t, 200, body).Similar(context.Background(), ann)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %+v %v", body, got, err)
		}
	}
}

// Whichever way Last.fm refuses the key, the error says so.
func TestSimilarFails(t *testing.T) {
	for _, c := range []struct {
		status  int
		body    string
		refused bool
	}{
		{200, `{"error":4,"message":"Authentication failed"}`, true},
		{403, `{"error":10}`, true},
		{200, `{"error":26}`, true},
		{200, `{"error":33,"message":"Pro only"}`, true},
		{403, ``, false},
		{401, `<html>`, false},
		{200, `{"error":29}`, false},
		{500, ``, false},
		{200, `{}`, false},
		{200, `<html>`, false},
		{200, strings.Repeat(" ", maxAnswer+1), false},
	} {
		got, err := answering(t, c.status, c.body).Similar(context.Background(), ann)
		if err == nil || got != nil || errors.Is(err, model.ErrKeyRefused) != c.refused || strings.Contains(err.Error(), secret) {
			t.Errorf("%d %.40s: %v %v", c.status, c.body, got, err)
		}
	}
}

func TestSimilarAsks(t *testing.T) {
	var asked string
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Encode()
		w.Write([]byte(`{"similarartists":{"artist":[]}}`))
	})
	if _, err := c.Similar(context.Background(), ann); err != nil {
		t.Fatal(err)
	}
	if want := "api_key=s3cretkey&artist=Ann&autocorrect=1&format=json&limit=50&method=artist.getsimilar"; asked != want {
		t.Error(asked)
	}
}
