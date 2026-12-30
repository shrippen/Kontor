package plan_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// noTags are the fields of model.Book that no tag of an m4b holds.
var noTags = []string{"Genres", "ISBN", "Cover", "CoverBy", "Length"}

// Every other field of model.Book is written, read back, and removed again
// when emptied. A field new to the type that lacks its row in textTags fails
// here.
func TestEveryBookTag(t *testing.T) {
	const value = "2001" // right for every field, the year too
	for _, at := range reflect.VisibleFields(reflect.TypeFor[model.Book]()) {
		if slices.Contains(noTags, at.Name) {
			continue
		}
		var book model.Book
		field := reflect.ValueOf(&book).Elem().FieldByIndex(at.Index)
		switch field.Interface().(type) {
		case string:
			field.SetString(value)
		case []string:
			field.Set(reflect.ValueOf([]string{value}))
		case []model.BookSeries:
			field.Set(reflect.ValueOf([]model.BookSeries{{Name: value}}))
		default:
			t.Fatalf("%s: a field of a new kind", at.Name)
		}

		tags := plan.BookTags(book)
		if got := plan.ReadBook(tags); !reflect.DeepEqual(got, book) {
			t.Errorf("%s: written and read %+v", at.Name, got)
		}

		// Emptied by an edit, nothing says it any more.
		track := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: "Ann/Fog/a.m4b"}, Tags: tags}
		got, err := plan.EditBook(plan.BookEditing{Folder: "Ann/Fog", Was: book, Tracks: []plan.Wish{{Track: track, Sum: "sum"}}}, time.Time{})
		if err != nil {
			t.Errorf("%s: emptied: %v", at.Name, err)
			continue
		}
		left := maps.Clone(tags)
		for _, step := range got.Steps {
			for name, values := range step.After {
				left[name] = values
			}
		}
		if read := plan.ReadBook(left); !reflect.DeepEqual(read, model.Book{}) {
			t.Errorf("%s: emptied, the file still says %+v", at.Name, read)
		}
	}
}
