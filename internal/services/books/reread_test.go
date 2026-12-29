package books

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// What could not be read at first and can be now changes what is taken in: the
// preview of before goes. The joined file stays.
func TestReadAgain(t *testing.T) {
	for name, one := range map[string]struct {
		before string // what the list had, changed in JSON
		keeps  bool
	}{
		"nothing new": {`json_set(entry, '$.Again', json('true'))`, true},
		// As migration 0086 leaves a book, to have it read once more.
		"not heard": {`json_remove(entry, '$.Files[0].Said')`, true},
		"desc.txt":  {`json_set(entry, '$.Again', json('true'), '$.Description', '')`, false},
		"cover.jpg": {`json_set(entry, '$.Again', json('true'), '$.CoverFrom', '')`, false},
		"chapters":  {`json_set(entry, '$.Again', json('true'), '$.Chapters', json('[]'))`, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newIntake(t)
			w.fog(t)
			for _, name := range []string{"CD1/2.mp3", "CD1/10.mp3", "CD2/1.mp3"} {
				testkit.Audio(t, w.path(fogFolder+"/"+name), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "TITLE": {name}})
			}
			write(t, w.path(fogFolder+"/desc.txt"), "Wet and dark.")
			w.pass(t)
			if _, err := w.db.Exec("UPDATE waiting_books SET entry = " + one.before); err != nil {
				t.Fatal(err)
			}
			if err := w.AskPreview(fogFolder, nil); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			before := w.arrival(t, fogFolder)
			if before.Change == nil {
				t.Fatal(before.Failed)
			}
			w.pass(t)
			after := w.arrival(t, fogFolder)
			if after.Files[0].Said == nil {
				t.Error("not read anew")
			}
			if (after.Change != nil) != one.keeps || after.Work != before.Work {
				t.Errorf("preview %v, joined in %q", after.Change != nil, after.Work)
			}
		})
	}
}

// The part in the name of a series is one before the book is taken in, as the
// shelf reads it.
func TestSeriesNumber(t *testing.T) {
	book := model.WaitingBook{BookEntry: model.BookEntry{Book: model.Book{Title: "Fog", Authors: []string{"Ann"}, Series: []model.BookSeries{{Name: "Rain  #2"}}}}}
	got := book.Wanted()
	if read := plan.ReadBook(plan.BookTags(got)); got.Series[0] != (model.BookSeries{Name: "Rain", Part: "2"}) || read.Series[0] != got.Series[0] {
		t.Errorf("the page says %+v, the shelf %+v", got.Series, read.Series)
	}
}
