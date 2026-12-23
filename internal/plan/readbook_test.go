package plan

import (
	"reflect"
	"testing"

	"kontor/internal/model"
)

// What BookTags writes is read back: the main series, and of the date its year.
func TestReadBookReverse(t *testing.T) {
	want := sea
	want.Series, want.Date = sea.Series[:1], "2021"
	if got := ReadBook(BookTags(sea)); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nwant %+v", got, want)
	}
	if got := ReadBook(nil); !reflect.DeepEqual(got, model.Book{}) {
		t.Errorf("no tags: %+v", got)
	}
}

// Books tagged by others name their series in one of several tags.
func TestReadBookSeries(t *testing.T) {
	for name, c := range map[string]struct {
		tags model.Tags
		want []model.BookSeries
	}{
		"show":            {model.Tags{"TVSHOW": {"Fog Saga"}, "TVEPISODEID": {"3"}}, []model.BookSeries{{Name: "Fog Saga", Part: "3"}}},
		"movement":        {model.Tags{"MOVEMENTNAME": {"Fog Saga"}, "MOVEMENTNUMBER": {"3"}}, []model.BookSeries{{Name: "Fog Saga", Part: "3"}}},
		"grouping":        {model.Tags{"GROUPING": {"Fog Saga #2.5; All #7"}}, []model.BookSeries{{Name: "Fog Saga", Part: "2.5"}}},
		"grouping, plain": {model.Tags{"GROUPING": {"Fog Saga"}}, []model.BookSeries{{Name: "Fog Saga"}}},
		"series wins":     {model.Tags{"SERIES": {"Sea"}, "SERIES-PART": {"1"}, "TVSHOW": {"Fog"}, "TVEPISODEID": {"9"}}, []model.BookSeries{{Name: "Sea", Part: "1"}}},
		"blank series":    {model.Tags{"SERIES": {" "}, "TVSHOW": {"Fog"}}, []model.BookSeries{{Name: "Fog"}}},
		"part alone":      {model.Tags{"SERIES-PART": {"1"}}, nil},
	} {
		if got := ReadBook(c.tags).Series; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestReadBookOthers(t *testing.T) {
	got := ReadBook(model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Lee, Ann; Bo"}, "COMPOSER": {"Cy", "Di;Cy"}, "COMMENT": {"Wet."}, "YEAR": {"2001-02-03"}})
	want := model.Book{Title: "Fog", Authors: []string{"Lee, Ann", "Bo"}, Narrators: []string{"Cy", "Di"}, Description: "Wet.", Date: "2001"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nwant %+v", got, want)
	}
}
