package coverart

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

// answers gives each address its answer, else 404.
type answers struct {
	at    map[string]string
	moved map[string]string
	asked []string
}

func (a *answers) RoundTrip(req *http.Request) (*http.Response, error) {
	address := req.URL.String()
	a.asked = append(a.asked, address)
	body, ok := a.at[address]
	res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(body))}
	if next := a.moved[address]; next != "" {
		res.StatusCode = http.StatusFound
		res.Header.Set("Location", next)
	} else if !ok {
		res.StatusCode = http.StatusNotFound
	}
	return res, nil
}

func unpaced(a *answers) *Client {
	c := New(&http.Client{Transport: a}, "test")
	for _, s := range []source{c.archive, c.amazon, c.deezerAPI, c.deezerPics} {
		s.limiter.SetLimit(rate.Inf)
	}
	return c
}

const (
	releaseID = "11111111-1111-1111-1111-111111111111"
	listing   = "https://coverartarchive.org/release/" + releaseID
	isrc      = "DEAB12345678"
	track     = "https://api.deezer.com/track/isrc:" + isrc
)

func TestList(t *testing.T) {
	a := &answers{at: map[string]string{listing: `{"images":[
		{"front":true,"types":["Front"],"image":"http://coverartarchive.org/release/x/1.jpg","thumbnails":{"1200":"http://coverartarchive.org/release/x/1-1200.jpg"}},
		{"types":["Medium"],"comment":"CD 2","image":"http://coverartarchive.org/release/x/2.jpg","thumbnails":{}}]}`}}
	got, err := unpaced(a).List(context.Background(), Release, releaseID)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	want := []Image{
		{Address: "https://coverartarchive.org/release/x/1-1200.jpg", Front: true},
		{Address: "https://coverartarchive.org/release/x/2.jpg", Medium: true, Comment: "CD 2"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%+v, want %+v", got[i], want[i])
		}
	}
	if none, err := unpaced(&answers{}).List(context.Background(), Release, releaseID); err != nil || none != nil {
		t.Errorf("404: %v %v", none, err)
	}
}

// A picture is loaded from the archive's hosts only, whatever a redirect says.
func TestLoadHosts(t *testing.T) {
	a := &answers{moved: map[string]string{"https://coverartarchive.org/x.jpg": "https://127.0.0.1/x.jpg"}}
	for _, address := range []string{"https://coverartarchive.org/x.jpg", "https://example.org/x.jpg", "http://coverartarchive.org/y.jpg"} {
		if _, err := unpaced(a).Load(context.Background(), address); err == nil {
			t.Errorf("%s: loaded", address)
		}
	}
	for _, asked := range a.asked {
		if !strings.HasPrefix(asked, "https://coverartarchive.org/") {
			t.Errorf("asked %s", asked)
		}
	}
}

func TestDeezer(t *testing.T) {
	a := &answers{at: map[string]string{track: `{"album":{"id":1,"title":"Fog","cover_xl":"https://cdn-images.dzcdn.net/images/cover/a.jpg"}}`}}
	album, err := unpaced(a).Deezer(context.Background(), isrc)
	if err != nil || album.Title != "Fog" || album.Cover == "" {
		t.Fatal(album, err)
	}

	for answer, want := range map[string]error{`{"error":{"code":800}}`: nil, `{"error":{"code":4}}`: model.ErrTooMany} {
		album, err := unpaced(&answers{at: map[string]string{track: answer}}).Deezer(context.Background(), isrc)
		if !errors.Is(err, want) || album.Cover != "" {
			t.Errorf("%s: %+v %v", answer, album, err)
		}
	}
	for _, bad := range []string{"<html>", `{"error":{"code":9}}`} {
		if _, err := unpaced(&answers{at: map[string]string{track: bad}}).Deezer(context.Background(), isrc); err == nil {
			t.Errorf("%s: taken", bad)
		}
	}

	asked := &answers{}
	if _, err := unpaced(asked).Deezer(context.Background(), "../album/1"); !errors.Is(err, ErrISRC) || len(asked.asked) != 0 {
		t.Errorf("%v, asked %q", err, asked.asked)
	}
	if _, err := unpaced(asked).LoadDeezer(context.Background(), "https://example.org/a.jpg"); err == nil || len(asked.asked) != 0 {
		t.Errorf("a foreign picture: %v, asked %q", err, asked.asked)
	}
}
