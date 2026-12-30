package books

import (
	"reflect"
	"slices"
	"testing"

	"kontor/internal/model"
)

// noForm are the fields of model.Book the owner cannot type.
var noForm = []string{"Genres", "ISBN", "Cover", "CoverBy", "Length"}

// Every other field of model.Book reaches the form, what Seen is made of, the
// choice from a service and what is taken from one. A field new to the type
// that lacks its row in bookFields, or in Book.Clean, fails here.
func TestEveryBookField(t *testing.T) {
	const value = "2001" // right for every field, the year too
	for _, at := range reflect.VisibleFields(reflect.TypeFor[model.Book]()) {
		if slices.Contains(noForm, at.Name) {
			continue
		}
		book, untidy := saying(t, at, value), saying(t, at, " "+value+"\t ")

		if got := untidy.Clean(); !reflect.DeepEqual(got, book) {
			t.Errorf("%s: Clean gives %+v", at.Name, got)
		}
		if !slices.Contains(Values(book), value) {
			t.Errorf("%s: not among the values of the form and Seen", at.Name)
			continue
		}
		for name, text := range Texts(book) {
			if got := (Edits{name: text}).On(model.Book{}); text == value && !reflect.DeepEqual(got, book) {
				t.Errorf("%s: typed as %s gives %+v", at.Name, name, got)
			}
		}
		if got := cleanBook(book); !reflect.DeepEqual(got, book) {
			t.Errorf("%s: of a foreign book is kept %+v", at.Name, got)
		}

		offeredAndTaken(t, at.Name, book, value)
	}
}

// saying is a book with a text in one field.
func saying(t *testing.T, at reflect.StructField, text string) model.Book {
	t.Helper()
	var b model.Book
	field := reflect.ValueOf(&b).Elem().FieldByIndex(at.Index)
	switch field.Interface().(type) {
	case string:
		field.SetString(text)
	case []string:
		field.Set(reflect.ValueOf([]string{text}))
	case []model.BookSeries:
		field.Set(reflect.ValueOf([]model.BookSeries{{Name: text}}))
	default:
		t.Fatalf("%s: a field of a new kind", at.Name)
	}
	return b
}

// offeredAndTaken checks that a service's value is offered, and taken whole.
func offeredAndTaken(t *testing.T, name string, book model.Book, value string) {
	t.Helper()
	offered := Arrival{WaitingBook: model.WaitingBook{Offer: &model.BookOffer{Book: book}}}
	choices := offered.Choices()
	if len(choices) != 1 || choices[0].Theirs != value {
		t.Errorf("%s: choices %+v", name, choices)
		return
	}
	var taken model.Book
	for _, f := range bookFields {
		if f.name == choices[0].Field {
			f.take(&taken, book)
		}
	}
	if !reflect.DeepEqual(taken, book) {
		t.Errorf("%s: taken %+v", name, taken)
	}
}
