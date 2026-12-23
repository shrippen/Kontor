package model

import (
	"reflect"
	"testing"
)

func TestCleanBook(t *testing.T) {
	got := Book{Title: " Fog\t at\nsea\x00 \xff", ASIN: "b00000000x ", Date: "2001/2", Authors: []string{"Ann  Lee;Bob", "Bob", " ; "},
		Series: []BookSeries{{Name: "War;  Peace", Part: " 1 "}, {Name: "All"}}, Description: "\r\na\r\rb\x01c\td\r\n"}.Clean()
	want := Book{Title: "Fog at sea \ufffd", ASIN: "B00000000X", Date: "2001", Authors: []string{"Ann Lee", "Bob"},
		Series: []BookSeries{{Name: "War, Peace", Part: "1"}}, Description: "a\n\nb c\td"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if again := got.Clean(); !reflect.DeepEqual(again, got) {
		t.Errorf("cleaned twice: %+v", again)
	}
	for in, want := range map[string]string{"2001": "2001", "20010203": "20010203", "soon": "soon", "": ""} {
		if got := (Book{Date: in}).Clean().Date; got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
	if b := (Book{Series: []BookSeries{{Name: " \n"}}}).Clean(); b.Series != nil || b.Authors != nil {
		t.Errorf("nothing became %+v", b)
	}
}

// Books and drafts stored before there was a clean form are read in it.
func TestWantedClean(t *testing.T) {
	book := WaitingBook{BookEntry: BookEntry{Book: Book{Title: "Fog  1"}}}
	if got := book.Wanted().Title; got != "Fog 1" {
		t.Errorf("as read: %q", got)
	}
	book.Draft = &Book{Title: "Fog\n2"}
	if got := book.Wanted().Title; got != "Fog 2" || book.Draft.Title != "Fog\n2" {
		t.Errorf("as entered: %q", got)
	}
}

func TestCleanSeries(t *testing.T) {
	for in, want := range map[BookSeries]BookSeries{
		{Name: "Rain  #2"}:             {Name: "Rain", Part: "2"},
		{Name: "Rain #2", Part: " 2 "}: {Name: "Rain", Part: "2"},
		{Name: "Rain #2", Part: "3"}:   {Name: "Rain #2", Part: "3"},
		{Name: "#2"}:                   {Name: "#2"},
		{Name: "Rain #two"}:            {Name: "Rain #two"},
	} {
		if got := (Book{Series: []BookSeries{in}}).Clean().Series[0]; got != want {
			t.Errorf("%+v became %+v", in, got)
		}
	}
}
