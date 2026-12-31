package audible

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"kontor/internal/model"
)

type answers func(*http.Request) (int, string)

func (a answers) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := a(req)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

// fog is made up, in the form Audible answers: a book, one with little known
// and an episode of a podcast.
const fog = `{"product_filters":[],"total_results":3,"products":[
{"asin":"B000000001","content_type":"Product","content_delivery_type":"MultiPartBook","title":"Fog ","subtitle":"A Novel",
"authors":[{"asin":"B1","name":"Ann Sea"},{"name":"Ann Sea"},{"name":"Cy Long — Translator"},{"name":"Sea GbR — Other"},{"name":"Bo"}],
"narrators":[{"name":"Cy Long"}],"series":[{"asin":"B2","title":"Weather","sequence":"2.5","url":"/pd/x"},{"title":"All","sequence":""}],
"release_date":"2021-05-24","publisher_name":"Sea Audio","language":"german",
"product_images":{"500":"https://m.example/f.jpg"},"runtime_length_min":61},
{"asin":"3000000002","content_type":"Product","title":"Rain"},
{"asin":"B000000003","content_type":"Podcast","title":"Fog, Episode 1"}]}`

func TestSearch(t *testing.T) {
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		want := "https://api.audible.co.uk/1.0/catalog/products?author=Ann+Sea&num_results=10&response_groups=contributors%2Cmedia%2Cseries&title=Fog+%26+Rain"
		if req.URL.String() != want || req.Header.Get("User-Agent") != agent {
			t.Errorf("%s %v", req.URL, req.Header)
		}
		return http.StatusOK, fog
	})})
	got, err := c.Search(context.Background(), " Ann Sea", "Fog & Rain ", "uk")
	want := []model.Book{
		{ASIN: "B000000001", Title: "Fog", Subtitle: "A Novel", Authors: []string{"Ann Sea", "Bo"}, Narrators: []string{"Cy Long"},
			Series: []model.BookSeries{{Name: "Weather", Part: "2.5"}, {Name: "All"}}, Date: "2021-05-24", Publisher: "Sea Audio",
			Language: "german", Cover: "https://m.example/f.jpg", Length: 61 * time.Minute},
		{ASIN: "3000000002", Title: "Rain"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

// One of author and title is enough; the other is left out.
func TestSearchByOne(t *testing.T) {
	var asked string
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		asked = req.URL.RawQuery
		return http.StatusOK, `{"products":[],"total_results":0}`
	})})
	got, err := c.Search(context.Background(), "", "Fog", "us")
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("nothing found: %#v %v", got, err)
	}
	if strings.Contains(asked, "author=") || !strings.Contains(asked, "title=Fog") {
		t.Error(asked)
	}
}

// Audible parts a role with either dash; the series of the publication comes first.
func TestRolesAndMainSeries(t *testing.T) {
	const roles = `{"products":[{"asin":"B000000001","title":"Fog",
"authors":[{"name":"Ann Sea"},{"name":"Cy Long - translator"},{"name":"Di Roe - traducteur"}],
"publication_name":"Weather","series":[{"title":"Weather: Coast","sequence":"1"},{"title":"Weather","sequence":"8"}]}]}`
	c := New(&http.Client{Transport: answers(func(*http.Request) (int, string) { return http.StatusOK, roles })})
	got, err := c.Search(context.Background(), "Ann", "Fog", "fr")
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	series := []model.BookSeries{{Name: "Weather", Part: "8"}, {Name: "Weather: Coast", Part: "1"}}
	if !reflect.DeepEqual(got[0].Authors, []string{"Ann Sea"}) || !reflect.DeepEqual(got[0].Series, series) {
		t.Errorf("%q %+v", got[0].Authors, got[0].Series)
	}
}

func TestBrokenAnswers(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{429, "", "too many"},
		{500, "", "status 500"},
		{200, "{", "unexpected EOF"},
		{200, "<html>", "invalid character"},
		{200, `{"products":{}}`, "cannot unmarshal"},
		{200, `{"products":[{"asin":"B000000001","title":"Fog","authors":"Ann"}]}`, "cannot unmarshal"},
		{200, `{}`, "no list of products"},
		{200, `{"items":[]}`, "no list of products"},
		{200, `{"products":[{"asin":"B000000001"},{"name":"Fog"}]}`, "without ASIN or title"},
	} {
		c := New(&http.Client{Transport: answers(func(*http.Request) (int, string) { return tc.status, tc.body })})
		got, err := c.Search(context.Background(), "Ann", "Fog", "de")
		if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d %q: %v %v", tc.status, tc.body, got, err)
		}
		if changed := tc.status == http.StatusOK; errors.Is(err, ErrAnswer) != changed {
			t.Errorf("%d %q: %v", tc.status, tc.body, err)
		}
	}
}

func TestShops(t *testing.T) {
	if got := slices.Sorted(maps.Keys(shops)); !slices.Equal(got, model.AudibleShops) {
		t.Errorf("%q", got)
	}
}

func TestNotAsked(t *testing.T) {
	c := New(&http.Client{Transport: answers(func(req *http.Request) (int, string) {
		t.Error("asked", req.URL)
		return http.StatusOK, `{"products":[]}`
	})})
	if _, err := c.Search(context.Background(), " ", "", "de"); !errors.Is(err, errQuery) {
		t.Error(err)
	}
	for _, region := range []string{"", "xx", "com"} {
		if _, err := c.Search(context.Background(), "Ann", "Fog", region); !errors.Is(err, errRegion) {
			t.Errorf("%q: %v", region, err)
		}
	}
}

// cut is an answer that breaks off.
type cut struct{ err error }

func (c cut) RoundTrip(req *http.Request) (*http.Response, error) {
	body := io.MultiReader(strings.NewReader(`{"asin":`), iotest.ErrReader(c.err))
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body), Header: http.Header{}, Request: req}, nil
}

// An answer that did not arrive says nothing about its form.
func TestCutAnswer(t *testing.T) {
	for _, why := range []error{context.DeadlineExceeded, io.ErrUnexpectedEOF} {
		c := New(&http.Client{Transport: cut{why}})
		if _, err := c.Search(context.Background(), "Ann", "Fog", "de"); !errors.Is(err, why) || errors.Is(err, ErrAnswer) {
			t.Errorf("%v: %v", why, err)
		}
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	c := New(&http.Client{Transport: answers(func(*http.Request) (int, string) { return http.StatusTooManyRequests, "" })})
	if _, err := c.Search(context.Background(), "Ann", "Fog", "de"); err == nil || err.Error() != `audible search "Ann" "Fog": too many requests` {
		t.Error(err)
	}
	if _, err := c.Volumes(context.Background(), "S000000001", "de"); err == nil || err.Error() != "audible series: too many requests" {
		t.Error(err)
	}
}
