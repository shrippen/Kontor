package bookcare

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// readShelf reads the library and serves the queue of changes.
func (w intake) readShelf(t *testing.T) {
	t.Helper()
	w.rescan(t)
	serving(t, w.in.Fixes)
}

// kept counts the contents stored for a change.
func (w intake) kept(t *testing.T, id int64) (n int) {
	t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM contents WHERE change_id = ?", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// twoBooks is a folder whose files name different books.
func twoBooks(t *testing.T) intake {
	t.Helper()
	w := newIntake(t)
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	testkit.Audio(t, w.annPath("Fog/b.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	w.readShelf(t)
	return w
}

// Files of several books are not all given what one of them is to say.
func TestEditBookMixed(t *testing.T) {
	w := twoBooks(t)
	now, err := w.Editing(novels, editedFog)
	if err != nil || now.Why != fixMixed {
		t.Errorf("why %q %v", now.Why, err)
	}
	if err := w.AskEdit(novels, editedFog, w.wanted(t, books.Edits{books.FieldTitle: "Mist"})); !errors.As(err, new(FixSkip)) {
		t.Errorf("asked: %v", err)
	}
}

// The job asks the files themselves: an old catalogue does not know what they name.
func TestEditBookMixedOnDisk(t *testing.T) {
	w := twoBooks(t)
	if _, err := w.db.Exec("UPDATE books SET said = ''"); err != nil {
		t.Fatal(err)
	}
	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldTitle: "Mist"}))
	var skip FixSkip
	if !errors.As(now.Failed, &skip) || skip.Why != fixMixed || now.Planned != nil {
		t.Errorf("%v %+v", now.Failed, now.Planned)
	}
}

// A book whose folder holds another is changed, and that one is left alone.
func TestEditBookAroundAnother(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	testkit.Audio(t, w.annPath("Fog/Sea/b.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	write(t, w.annPath("Fog/Sea/desc.txt"), "Of the sea.\n")
	write(t, w.annPath("Fog/Sea/cover.jpg"), string(jpegData(t, 3)))
	w.readShelf(t)
	before := testkit.Tree(t, w.library())

	want := w.wanted(t, books.Edits{books.FieldTitle: "Mist", books.FieldAbout: "New."})
	want.Cover, want.Picture = CoverUploaded, jpegData(t, 1)
	now := w.previewed(t, want)
	if now.Failed != nil || now.Planned == nil {
		t.Fatalf("%v %+v", now.Failed, now.Planned)
	}
	w.written(t, now.Planned.ID)
	after := testkit.Tree(t, w.library())
	for name, sum := range before {
		if strings.Contains(name, "/Sea/") && after[name] != sum {
			t.Errorf("%s was touched", name)
		}
	}
	w.undone(t, 1)
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// Items other programs keep under the name of a changed tag go with it.
func TestEditBookDropsTwins(t *testing.T) {
	w := newIntake(t)
	writer := apply.New(w.folders[novels], apply.Writable)
	writer.DropTwins() // as cmd/kontor does for books
	w.use(novels, writer)
	w.restart(t)
	file := w.annPath("Fog/a.m4b")
	testkit.Audio(t, file, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "PART": {"9"}, "MOOD": {"mine"}})
	testkit.Foreign(t, file, "PART")
	testkit.Foreign(t, file, "MOOD")
	w.readShelf(t)

	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldSeries: "Saga"}))
	if now.Failed != nil || now.Planned == nil {
		t.Fatalf("%v %+v", now.Failed, now.Planned)
	}
	w.written(t, now.Planned.ID)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("name\x00\x00\x00\x00PART")) {
		t.Error("PART of tone is still there")
	}
	if !bytes.Contains(data, []byte("name\x00\x00\x00\x00MOOD")) {
		t.Error("MOOD of tone is gone")
	}
}

// What was only guessed from the folder is not written while it stays.
func TestEditBookKeepsGuesses(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.annPath("Fog/a.m4b"), model.Tags{"MOOD": {"mine"}})
	w.readShelf(t)

	now := w.previewed(t, w.wanted(t, books.Edits{books.FieldYear: "2001"}))
	if now.Failed != nil || now.Planned == nil {
		t.Fatalf("%v %+v", now.Failed, now.Planned)
	}
	w.written(t, now.Planned.ID)
	tags := w.tagsOf(t, "a.m4b")
	if !slices.Equal(tags["DATE"], []string{"2001"}) {
		t.Errorf("year: %v", tags)
	}
	for _, name := range []string{"ALBUM", "TITLE", "ARTIST", "ALBUMARTIST"} {
		if len(tags[name]) != 0 {
			t.Errorf("%s written: %v", name, tags[name])
		}
	}
}

// The picture uploaded for the last preview goes on into the next one.
func TestEditBookKeepsUpload(t *testing.T) {
	w := shelved(t, "a.m4b")
	want := w.wanted(t, nil)
	want.Cover = CoverUploaded
	if err := w.AskEdit(novels, editedFog, want); !errors.Is(err, ErrNoPicture) {
		t.Errorf("no picture yet: %v", err)
	}
	want.Picture = jpegData(t, 1)
	w.previewed(t, want)

	want.Picture, want.Fields[books.FieldTitle] = nil, "Mist"
	second := w.previewed(t, want)
	if second.Failed != nil || second.Planned == nil {
		t.Fatalf("%v %+v", second.Failed, second.Planned)
	}
	if cover, err := w.PreviewCover(novels, second.Planned.ID); err != nil || !bytes.Equal(cover, jpegData(t, 1)) {
		t.Errorf("cover: %d bytes, %v", len(cover), err)
	}
}

// A preview of the other kind frees the picture of the one before.
func TestEditBookFreesPicture(t *testing.T) {
	w := shelved(t, "a.m4b")
	want := w.wanted(t, nil)
	want.Cover, want.Picture = CoverUploaded, jpegData(t, 1)
	first := w.previewed(t, want)
	if first.Planned == nil || first.Planned.Kind != model.ChangePicture || w.kept(t, first.Planned.ID) == 0 {
		t.Fatalf("%+v", first)
	}
	want.Fields[books.FieldTitle] = "Mist"
	second := w.previewed(t, want)
	if second.Planned == nil || second.Planned.Kind != model.ChangeEdit {
		t.Fatalf("%+v", second)
	}
	if n := w.kept(t, first.Planned.ID); n != 0 {
		t.Errorf("%d contents of the first preview", n)
	}
}
