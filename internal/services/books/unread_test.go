package books

import (
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

const seaFolder = "auto/AudioDrama/Sea"

// unread is a book as migration 0086 leaves it: nothing known of subtitle and
// publisher until the next pass, a draft that says nothing of them.
func unread(t *testing.T) intake {
	t.Helper()
	w := newIntake(t)
	testkit.Audio(t, w.path(seaFolder+"/sea.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann Lee"},
		"SUBTITLE": {"A Novel"}, "PUBLISHER": {"House"}})
	w.pass(t)
	if err := w.Save(seaFolder, Edits{FieldYear: "2001"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(`UPDATE waiting_books SET entry = json_remove(entry, '$.Files[0].Said', '$.Subtitle', '$.Publisher'),
		draft = json_remove(draft, '$.Subtitle', '$.Publisher')`); err != nil {
		t.Fatal(err)
	}
	return w
}

// keepsHouse reads the book again and makes sure it has what its file says.
func (w intake) keepsHouse(t *testing.T, subtitle, publisher string) {
	t.Helper()
	w.pass(t)
	got := w.arrival(t, seaFolder).Wanted()
	if got.Subtitle != subtitle || got.Publisher != publisher {
		t.Errorf("wanted %q, %q; want %q, %q", got.Subtitle, got.Publisher, subtitle, publisher)
	}
}

// What is saved before the book is read again says nothing of the fields
// nobody has seen.
func TestSaveUnread(t *testing.T) {
	w := unread(t)
	if err := w.Save(seaFolder, Edits{FieldYear: "2002"}); err != nil {
		t.Fatal(err)
	}
	w.keepsHouse(t, "A Novel", "House")
}

// A book that is not read again yet gets no preview: it would take the tags
// nobody knows of.
func TestPreviewUnread(t *testing.T) {
	w := unread(t)
	if err := w.AskPreview(seaFolder, Edits{FieldYear: "2002"}); !errors.Is(err, ErrNotNow) {
		t.Errorf("asked: %v", err)
	}
	w.idle(t)
	if found := w.arrival(t, seaFolder); found.Change != nil {
		t.Error("a preview of an unread book")
	}
	w.keepsHouse(t, "A Novel", "House")
}

// Nor does one asked before a restart, which runs before the pass.
func TestPreviewUnreadRestart(t *testing.T) {
	w := unread(t)
	if err := w.previewWork(seaFolder, struct{}{})(t.Context()); !errors.Is(err, ErrNotNow) {
		t.Errorf("made: %v", err)
	}
	if found := w.arrival(t, seaFolder); found.Change != nil {
		t.Error("a preview of an unread book")
	}
}

// What the owner empties once the book is read stays empty.
func TestEmptiedAfterRead(t *testing.T) {
	w := unread(t)
	w.pass(t)
	if err := w.Save(seaFolder, Edits{FieldSubtitle: "", FieldPublisher: ""}); err != nil {
		t.Fatal(err)
	}
	w.keepsHouse(t, "", "")
}

// A preview from before migration 0086 stays, unless the files turn out to say
// more than it was made of.
func TestPreviewFromBefore(t *testing.T) {
	for name, one := range map[string]struct {
		tags  model.Tags
		keeps bool
	}{
		"nothing new": {model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann Lee"}}, true},
		"publisher":   {model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann Lee"}, "PUBLISHER": {"House"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newIntake(t)
			testkit.Audio(t, w.path(seaFolder+"/sea.m4b"), one.tags)
			w.pass(t)
			if err := w.AskPreview(seaFolder, nil); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			if _, err := w.db.Exec(`UPDATE waiting_books SET entry = json_remove(entry, '$.Files[0].Said', '$.Publisher')`); err != nil {
				t.Fatal(err)
			}
			w.pass(t)
			after := w.arrival(t, seaFolder)
			if after.Files[0].Said == nil || (after.Change != nil) != one.keeps {
				t.Errorf("read %v, preview %v", after.Files[0].Said != nil, after.Change != nil)
			}
		})
	}
}
