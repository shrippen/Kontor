package library_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// named is editing with one track of these tags.
func named(t *testing.T, tags model.Tags) world {
	t.Helper()
	w := editing(t)
	for _, name := range []string{"1.flac", "2.flac"} {
		w.audio(t, editFolder+"/"+name, tags)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	return w
}

// written sends the form, writes its preview, and returns the tags of the
// first track.
func (w world) written(t *testing.T, want library.Wanted) model.Tags {
	t.Helper()
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if edit.Failed != nil {
		t.Fatal(edit.Failed)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatal(err)
	}
	if edit = w.settled(t); edit.Failed != nil {
		t.Fatal(edit.Failed)
	}
	return w.tags(t, "1.flac")
}

// The form has each tag under the name it has in the file: a mixer is no
// engineer, whatever other programs take for one.
func TestEditNamesApart(t *testing.T) {
	w := named(t, model.Tags{"ALBUM": {"Fog"}, "ENGINEER": {"Eve"}, "MIXER": {"Bob"}})
	want := w.untouched(t)
	want.Album["ENGINEER"] = "Eva"
	if got := w.written(t, want); fmt.Sprint(got["ENGINEER"], got["MIXER"]) != "[Eva] [Bob]" {
		t.Errorf("%v", got)
	}
}

// A form sent back as it came changes nothing, whatever the tags are named.
func TestEditUntouched(t *testing.T) {
	for name, tags := range map[string]model.Tags{
		"dates": {"YEAR": {"1999"}, "RELEASEDATE": {"1999-05-01"}},
		"names": {"MOOD ": {"calm"}, "A~B": {"x"}},
	} {
		w := named(t, tags)
		for range 20 {
			if err := w.library.AskEdit(editFolder, w.untouched(t)); !errors.Is(err, library.ErrSame) {
				t.Fatalf("%s: %v, want ErrSame", name, err)
			}
		}
	}
}

// A semicolon in a title is part of it; the preview counts the values of a
// tag that may have several.
func TestEditSemicolon(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Tracks[0]["TITLE"], want.Tracks[0]["ARTIST"] = "Stop; Go", "Ann; Bob"
	got := w.written(t, want)
	if !slices.Equal(got["TITLE"], []string{"Stop; Go"}) || !slices.Equal(got["ARTIST"], []string{"Ann", "Bob"}) {
		t.Errorf("%q %q", got["TITLE"], got["ARTIST"])
	}
}

// Asked twice, a preview is written once and nothing failed; a new preview
// forgets why the writing before it failed.
func TestEditTwice(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Album["LABEL"] = "A"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	planned := w.settled(t).Planned
	for range 2 {
		if err := w.library.AskWrite(editFolder, planned); err != nil && !errors.Is(err, library.ErrNoEdit) {
			t.Fatal(err)
		}
	}
	if edit := w.settled(t); edit.Failed != nil {
		t.Errorf("written, but %v", edit.Failed)
	}

	want = w.untouched(t)
	want.Album["LABEL"] = "B"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	planned = w.settled(t).Planned
	w.audio(t, editFolder+"/1.flac", model.Tags{"TITLE": {"mine"}})
	if err := w.library.AskWrite(editFolder, planned); err != nil {
		t.Fatal(err)
	}
	if edit := w.settled(t); edit.Failed == nil {
		t.Error("written over a changed file")
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	want = w.untouched(t)
	want.Album["LABEL"] = "C"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	if edit := w.settled(t); edit.Failed != nil || edit.Planned == 0 {
		t.Errorf("an old failure beside a new preview: %+v", edit)
	}
}
