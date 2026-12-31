package books

import (
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The subtitle in "©st3" is that of the book, on the shelf and in the inbox.
func TestOldSubtitleBook(t *testing.T) {
	old := func(path string) {
		testkit.Audio(t, path, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "MOOD": {"a mood long enough"}})
		testkit.OldSubtitle(t, path, "MOOD", "Then")
	}

	s, lib := fresh(t)
	old(filepath.Join(lib, "Ann/Fog/Fog.m4b"))
	scanned(t, s, Result{Books: 1, Read: 1})
	if got := book(t, s, "Ann/Fog"); got.Subtitle != "Then" {
		t.Errorf("shelf: %q", got.Subtitle)
	}

	w := newIntake(t)
	old(w.path("auto/Audiobooks/Fog/Fog.m4b"))
	w.pass(t)
	if got := w.arrival(t, "auto/Audiobooks/Fog"); got.Book.Subtitle != "Then" {
		t.Errorf("inbox: %q", got.Book.Subtitle)
	}
}
