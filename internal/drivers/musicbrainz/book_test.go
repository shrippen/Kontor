package musicbrainz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"kontor/internal/model"
)

// bookServer answers with body and keeps what was asked.
func bookServer(t *testing.T, body string, asked *[]*http.Request) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked != nil {
			*asked = append(*asked, r)
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	c := New(srv.URL, "test")
	c.limiter = rate.NewLimiter(rate.Inf, 1)
	return c
}

func TestSearchBooks(t *testing.T) {
	var asked []*http.Request
	c := bookServer(t, `{"releases":[{"id":"`+id+`","title":"The Fog","date":"2004","country":"DE","track-count":3,
"text-representation":{"language":"deu"},
"artist-credit":[{"name":"Ann Lee","joinphrase":" Gelesen von "},{"name":"Bob Ray","joinphrase":" & "},{"name":"Di Fox"}],
"media":[{"format":"CD"},{"format":"CD"}]},
{"id":"b","title":"Sea","artist-credit":[{"name":"Cy Orr"}]}]}`, &asked)

	hits, err := c.SearchBooks(context.Background(), ` Ann "the" Lee `, "The Fog")
	if err != nil {
		t.Fatal(err)
	}
	want := []model.BookHit{
		{Book: model.Book{Title: "The Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob Ray", "Di Fox"}, Date: "2004", Language: "german"},
			ID: id, Country: "DE", Format: "CD + CD", Tracks: 3},
		{Book: model.Book{Title: "Sea", Authors: []string{"Cy Orr"}}, ID: "b"},
	}
	if !reflect.DeepEqual(hits, want) {
		t.Errorf("%+v, want %+v", hits, want)
	}

	query := asked[0].URL.Query()
	wantQuery := `release:"The Fog" AND artist:"Ann \"the\" Lee" AND ` + bookKinds
	if asked[0].URL.Path != "/release" || query.Get("query") != wantQuery || query.Get("limit") != "25" {
		t.Errorf("asked %s", asked[0].URL)
	}
}

// One of author and title is enough; the other is not asked for.
func TestSearchBooksByOne(t *testing.T) {
	for _, c := range []struct{ author, title, want string }{
		{"Ann", "  ", `artist:"Ann" AND ` + bookKinds},
		{"", "Fog", `release:"Fog" AND ` + bookKinds},
	} {
		var asked []*http.Request
		hits, err := bookServer(t, `{"releases":[]}`, &asked).SearchBooks(context.Background(), c.author, c.title)
		if err != nil || len(hits) != 0 {
			t.Fatalf("%v, %v", hits, err)
		}
		if query := asked[0].URL.Query().Get("query"); query != c.want {
			t.Errorf("asked %s, want %s", query, c.want)
		}
	}
}

func TestSearchBooksErrors(t *testing.T) {
	var asked []*http.Request
	if _, err := bookServer(t, "", &asked).SearchBooks(context.Background(), " ", ""); !errors.Is(err, errBookQuery) || len(asked) != 0 {
		t.Errorf("empty: %v, %d requests", err, len(asked))
	}
	if _, err := bookServer(t, "<html>", nil).SearchBooks(context.Background(), "Ann", ""); err == nil {
		t.Error("broken answer taken")
	}
}

// vocal is a relation of someone who speaks.
func vocal(name string) string {
	return `{"type":"vocal","attributes":["spoken vocals"],"artist":{"name":"` + name + `"}}`
}

// series is a relation to a series a release or its group is part of.
func series(name, number string) string {
	return `{"type":"part of","series":{"name":"` + name + `"},"attribute-values":{"number":"` + number + `"}}`
}

func TestBook(t *testing.T) {
	body := `{"id":"` + id + `","title":"The Fog","date":"2004-10-04","asin":"B00004ZID7",
"text-representation":{"language":"eng"},
"label-info":[{"label":{"name":"[no label]"}},{"catalog-number":"1"},{"label":{"name":"Fog House"}}],
"artist-credit":[{"name":"Ann Lee","joinphrase":", Read By "},{"name":"Bob Ray"}],
"relations":[{"type":"audio director","artist":{"name":"Eve"}},
  {"type":"vocal","attributes":["choir vocals"],"artist":{"name":"Choir"}},` + vocal("Di Fox") + `,` + vocal("Bob Ray") + `,` + series("Other", "7") + `],
"release-group":{"relations":[` + series("Weather", "2") + `]},
"media":[
 {"tracks":[{"title":"One","length":1000,"recording":{"relations":[` + vocal("Di Fox") + `]}},
   {"title":"Two","length":2000,"recording":{"relations":[{"type":"vocal","attributes":["spoken vocals"],"target-credit":"Old Gil","artist":{"name":"Gil"}}]}}]},
 {"tracks":[{"title":"Three","length":500,"recording":{"relations":[]}}]}]}`
	var asked []*http.Request
	book, chapters, _, err := bookServer(t, body, &asked).Book(context.Background(), "https://musicbrainz.org/release/"+id)
	if err != nil {
		t.Fatal(err)
	}

	want := model.Book{Title: "The Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob Ray", "Di Fox", "Old Gil"},
		Series: []model.BookSeries{{Name: "Weather", Part: "2"}}, Date: "2004-10-04", Publisher: "Fog House", Language: "english", Length: 3500 * time.Millisecond}
	if !reflect.DeepEqual(book, want) {
		t.Errorf("%+v, want %+v", book, want)
	}
	wantChapters := model.BookChapters{Length: 3500 * time.Millisecond, Chapters: []model.Chapter{
		{Title: "One"}, {Start: time.Second, Title: "Two"}, {Start: 3 * time.Second, Title: "Three"}}}
	if !reflect.DeepEqual(chapters, wantChapters) {
		t.Errorf("%+v, want %+v", chapters, wantChapters)
	}
	if asked[0].URL.Path != "/release/"+id || asked[0].URL.Query().Get("inc") != bookIn {
		t.Errorf("asked %s", asked[0].URL)
	}
}

// The publisher of a release is its label, which has to be asked for.
func TestBookAsksLabels(t *testing.T) {
	var asked []*http.Request
	if _, _, _, err := bookServer(t, `{"id":"`+id+`","title":"Fog"}`, &asked).Book(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if inc := asked[0].URL.Query().Get("inc"); !slices.Contains(strings.Fields(inc), "labels") {
		t.Error(inc)
	}
}

// A release without a series on its group may have one itself; a track
// without length leaves no chapters. After a merge the answer has a new ID.
func TestBookSparse(t *testing.T) {
	body := `{"id":"new","title":"Sea","text-representation":{"language":"mul"},
"relations":[` + series("Tides", "") + `],"release-group":{"relations":[]},
"media":[{"tracks":[{"title":"One","length":1000}]},{"tracks":[{"title":"Two","length":null}]}]}`
	book, chapters, _, err := bookServer(t, body, nil).Book(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	want := model.Book{Title: "Sea", Series: []model.BookSeries{{Name: "Tides"}}}
	if !reflect.DeepEqual(book, want) || chapters.Chapters != nil || chapters.Length != 0 {
		t.Errorf("%+v, %+v", book, chapters)
	}
}

func TestBookErrors(t *testing.T) {
	for name, body := range map[string]string{"broken": "<html>", "no title": `{"id":"` + id + `","title":" "}`} {
		if _, _, _, err := bookServer(t, body, nil).Book(context.Background(), id); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, _, _, err := server(t, "", http.StatusNotFound).Book(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if _, _, _, err := server(t, "").Book(context.Background(), "../artist/x"); !errors.Is(err, ErrID) {
		t.Errorf("bad id: %v", err)
	}
}

// What is no file of the book is no chapter, adds no length and no narrator:
// a bonus DVD, a video and the data track of a CD. A hidden track before the
// first is one.
func TestBookSkipsVideo(t *testing.T) {
	track := func(title, speaker string, video bool) string {
		return fmt.Sprintf(`{"title":%q,"length":1000,"recording":{"video":%t,"relations":[%s]}}`, title, video, vocal(speaker))
	}
	body := `{"id":"` + id + `","title":"Sea","media":[
{"format":"CD","pregap":` + track("Hidden", "Ann", false) + `,"tracks":[` + track("One", "Ann", false) + `,` +
		track("Clip", "Bo", true) + `,` + track("[data track]", "Cy", false) + `]},
{"format":"DVD-Video","tracks":[` + track("Making of", "Di", false) + `]},
{"format":"Blu-ray","tracks":[{"title":"Film","length":null}]}]}`
	book, chapters, _, err := bookServer(t, body, nil).Book(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}

	want := model.BookChapters{Length: 2 * time.Second, Chapters: []model.Chapter{{Title: "Hidden"}, {Start: time.Second, Title: "One"}}}
	if !reflect.DeepEqual(chapters, want) || book.Length != want.Length {
		t.Errorf("%+v (length %s), want %+v", chapters, book.Length, want)
	}
	if !reflect.DeepEqual(book.Narrators, []string{"Ann"}) {
		t.Errorf("narrators %q", book.Narrators)
	}
}

// A disc without tracks makes the book incomplete: no chapters, no length.
func TestBookEmptyMedium(t *testing.T) {
	body := `{"id":"` + id + `","title":"Sea","media":[
{"format":"CD","tracks":[{"title":"One","length":1000}]},{"format":"CD","track-count":0}]}`
	book, chapters, _, err := bookServer(t, body, nil).Book(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if chapters.Chapters != nil || chapters.Length != 0 || book.Length != 0 {
		t.Errorf("%+v (length %s)", chapters, book.Length)
	}
}

// One artist speaks once, whatever he is called; the credit's name wins.
func TestBookNarratorOnce(t *testing.T) {
	speaker := func(artist, name, credited string) string {
		return `{"type":"vocal","attributes":["spoken vocals"],"target-credit":"` + credited + `","artist":{"id":"` + artist + `","name":"` + name + `"}}`
	}
	body := `{"id":"` + id + `","title":"Sea","artist-credit":[
{"name":"Ann","joinphrase":" read by ","artist":{"id":"1"}},{"name":"Bob Ray","artist":{"id":"2"}}],
"relations":[` + speaker("2", "Robert Ray", "") + `,` + speaker("1", "Ann Lee", "") + `,` +
		speaker("3", "Gil", "Old Gil") + `,` + speaker("3", "Gil", "") + `,` + speaker("", "Di", "") + `,` + speaker("", "Eve", "") + `]}`
	book, _, _, err := bookServer(t, body, nil).Book(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Bob Ray", "Ann", "Old Gil", "Di", "Eve"}; !reflect.DeepEqual(book.Narrators, want) {
		t.Errorf("narrators %q, want %q", book.Narrators, want)
	}
}

func TestNarratorHints(t *testing.T) {
	for _, hint := range []string{" read by ", " Narrated by ", ", gelesen von ", " Gesprochen von "} {
		got := bookFields{Credits: []credit{{Name: "Ann", Join: hint}, {Name: "Bob"}}}.book()
		if !reflect.DeepEqual(got.Authors, []string{"Ann"}) || !reflect.DeepEqual(got.Narrators, []string{"Bob"}) {
			t.Errorf("%q: %q read by %q", hint, got.Authors, got.Narrators)
		}
	}
}

// An answer of another form is told apart from no answer.
func TestBookAnswer(t *testing.T) {
	for _, body := range []string{"<html>", `{}`} {
		if _, _, _, err := bookServer(t, body, nil).Book(context.Background(), id); !errors.Is(err, ErrAnswer) {
			t.Errorf("book %s: %v", body, err)
		}
	}
	for _, body := range []string{"<html>", `{}`, `{"error":"x"}`} {
		if _, err := bookServer(t, body, nil).SearchBooks(context.Background(), "Ann", "Fog"); !errors.Is(err, ErrAnswer) {
			t.Errorf("search %s: %v", body, err)
		}
	}
	if hits, err := bookServer(t, `{"releases":[]}`, nil).SearchBooks(context.Background(), "Ann", "Fog"); err != nil || len(hits) != 0 {
		t.Errorf("nothing found: %v, %v", hits, err)
	}
}

// The cover may lie under the release group: its ID comes along, if it is one.
func TestBookGroup(t *testing.T) {
	for named, want := range map[string]string{id: id, "../x": "", "": ""} {
		body := `{"title":"Fog","release-group":{"id":"` + named + `"}}`
		if _, _, group, err := bookServer(t, body, nil).Book(context.Background(), id); err != nil || group != want {
			t.Errorf("%q: %q, %v", named, group, err)
		}
	}
}
