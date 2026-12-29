package books

import (
	"context"
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// typed is a book entered by hand, each field.
func typed(b model.Book) Edits {
	out := Edits{FieldTitle: b.Title, FieldAuthors: joined(b.Authors), FieldNarrators: joined(b.Narrators), FieldSeries: "", FieldPart: "", FieldSubtitle: b.Subtitle, FieldPublisher: b.Publisher,
		FieldYear: b.Date, FieldASIN: b.ASIN, FieldLanguage: b.Language, FieldAbout: b.Description}
	if len(b.Series) > 0 {
		out[FieldSeries], out[FieldPart] = b.Series[0].Name, b.Series[0].Part
	}
	return out
}

// The owner goes on typing while the files are joined: it is kept, no preview
// of the older fields stands, and the next one needs no joining.
func TestSaveWhileJoining(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	started, end := make(chan struct{}), make(chan struct{})
	w.joiner.do = func(_ context.Context, to string) error {
		close(started)
		<-end
		testkit.Audio(t, to, nil)
		return nil
	}
	if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	<-started
	err := w.Save(fogFolder, Edits{FieldAbout: "Later."})
	close(end)
	w.idle(t)
	found := w.arrival(t, fogFolder)
	if err != nil || found.Wanted().Description != "Later." || found.Change != nil || !errors.Is(found.Failed, errEdited) {
		t.Errorf("%v: %q, preview %v, %v", err, found.Wanted().Description, found.Change, found.Failed)
	}
	w.pass(t)
	if err := w.AskPreview(fogFolder, nil); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if found = w.arrival(t, fogFolder); found.Change == nil || len(w.joiner.calls) != 1 {
		t.Errorf("preview %v, joined %d times", found.Change, len(w.joiner.calls))
	}
}
