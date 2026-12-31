package audnexus

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"kontor/internal/model"
)

type answer func(*http.Request) (int, string)

func (a answer) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := a(req)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

// fog is made up, in the form Audnexus answers.
const fog = `{"asin":"B000000001","title":"Fog ","subtitle":"A Novel","authors":[{"asin":"B1","name":"Ann Sea"},{"name":"Ann Sea"},{"name":"Bo"}],
"narrators":[{"name":"Cy Long"}],"seriesPrimary":{"asin":"B2","name":"Weather","position":"2.5"},"seriesSecondary":{"name":"All","position":""},
"releaseDate":"2021-05-24T00:00:00.000Z","publisherName":"Sea Audio","language":"german","isbn":"9783837155662","image":"https://m.example/f.jpg",
"genres":[{"name":"Fiction","type":"genre"},{"name":"Suspense","type":"tag"}],"runtimeLengthMin":61,
"summary":"<p><b>A </b><i>storm</i>\n rises.</p> <p>Bo &amp; Ann<br/>run.</p>","rating":"4.9"}`

func TestBook(t *testing.T) {
	c := New(&http.Client{Transport: answer(func(req *http.Request) (int, string) {
		if req.URL.String() != "https://api.audnex.us/books/B000000001?region=de" || req.Header.Get("User-Agent") != agent {
			t.Errorf("%s %v", req.URL, req.Header)
		}
		return http.StatusOK, fog
	})})
	got, err := c.Book(context.Background(), "B000000001", "de")
	want := model.Book{ASIN: "B000000001", Title: "Fog", Subtitle: "A Novel", Authors: []string{"Ann Sea", "Bo"}, Narrators: []string{"Cy Long"},
		Series: []model.BookSeries{{Name: "Weather", Part: "2.5"}, {Name: "All"}}, Date: "2021-05-24", Publisher: "Sea Audio", Language: "german",
		Genres: []string{"Fiction"}, ISBN: "9783837155662", Description: "A storm rises.\n\nBo & Ann\n\nrun.", Cover: "https://m.example/f.jpg", Length: 61 * time.Minute}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestChapters(t *testing.T) {
	const sure = `{"isAccurate":true,"runtimeLengthMs":3000,"chapters":[{"startOffsetMs":0,"title":"Opening "},{"startOffsetMs":1500,"title":"One"}]}`
	body := sure
	c := New(&http.Client{Transport: answer(func(req *http.Request) (int, string) {
		if req.URL.String() != "https://api.audnex.us/books/383715565X/chapters?region=de" {
			t.Error(req.URL)
		}
		return http.StatusOK, body
	})})
	got, length, err := c.Chapters(context.Background(), "383715565X", "de")
	want := []model.Chapter{{Title: "Opening"}, {Start: 1500 * time.Millisecond, Title: "One"}}
	if err != nil || length != 3*time.Second || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v %v", got, length, err)
	}

	body = strings.Replace(sure, "true", "false", 1)
	if got, length, err := c.Chapters(context.Background(), "383715565X", "de"); err != nil || got != nil || length != 0 {
		t.Errorf("guessed ones: %+v %v %v", got, length, err)
	}
}

func TestFailures(t *testing.T) {
	for status, want := range map[int]string{404: ErrUnknown.Error(), 429: "too many", 500: "status 500", 200: "unexpected EOF"} {
		c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) { return status, "{" })})
		if _, err := c.Book(context.Background(), "B000000001", "us"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v", status, err)
		}
	}

	// What is no book is not asked for.
	c := New(&http.Client{Transport: answer(func(req *http.Request) (int, string) {
		t.Error("asked", req.URL)
		return http.StatusOK, "{}"
	})})
	for _, bad := range []string{"", "b000000001", "B00000000", "B000000001/x", "../authors"} {
		if _, err := c.Book(context.Background(), bad, "us"); !errors.Is(err, errASIN) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := c.Book(context.Background(), "B000000001", "xx"); !errors.Is(err, errRegion) {
		t.Error(err)
	}
}

// Audible appends what a person did to the name; only narrators keep it.
func TestRoles(t *testing.T) {
	const roles = `{"authors":[{"name":"Ann Sea"},{"name":"Cy Long - translator"},{"name":"Di Roe — Translator"},{"name":"Ed Poe – introduction"}],
"narrators":[{"name":"Cy Long"}]}`
	c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) { return http.StatusOK, roles })})
	got, err := c.Book(context.Background(), "B000000001", "us")
	if err != nil || !reflect.DeepEqual(got.Authors, []string{"Ann Sea"}) || !reflect.DeepEqual(got.Narrators, []string{"Cy Long"}) {
		t.Errorf("%q %q %v", got.Authors, got.Narrators, err)
	}
}

func TestPlain(t *testing.T) {
	for text, want := range map[string]string{
		"":                               "",
		"Intro:<ul><li>a</li><LI>b</ul>": "Intro:\n\na\n\nb",
		"<h2>Head</h2><p class=\"x\">x <b>y</b></p>": "Head\n\nx y",
		"a<br />b<br>c<pre>d</pre> &lt;p&gt;":        "a\n\nb\n\ncd <p>",
	} {
		if got := plain(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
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
		if _, err := c.Book(context.Background(), "B000000001", "de"); !errors.Is(err, why) || errors.Is(err, ErrAnswer) {
			t.Errorf("%v: %v", why, err)
		}
	}
}

// The pages know this error by its words (web/plain.go).
func TestBusyWords(t *testing.T) {
	c := New(&http.Client{Transport: answer(func(*http.Request) (int, string) { return http.StatusTooManyRequests, "" })})
	if _, err := c.Book(context.Background(), "B000000001", "us"); err == nil || err.Error() != `audnexus book "B000000001": too many requests` {
		t.Error(err)
	}
	if _, _, err := c.Chapters(context.Background(), "B000000001", "us"); err == nil || err.Error() != `audnexus chapters "B000000001": too many requests` {
		t.Error(err)
	}
}
