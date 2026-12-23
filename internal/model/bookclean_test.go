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
