package library_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A file behind a link in the library is read once, and again only after it
// changed.
func TestCheckSoundLink(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/1.flac", model.Tags{"TITLE": {"One"}})
	w.audio(t, "A/CD/2.flac", model.Tags{"TITLE": {"Two"}})
	if err := errors.Join(
		os.Mkdir(w.path("B"), 0o755),
		os.Symlink("../A/1.flac", w.path("B/1.flac")), // a file
		os.Symlink("../A/CD", w.path("B/CD")),         // a folder
	); err != nil {
		t.Fatal(err)
	}
	// Not w.scan and w.checked: testkit.Tree does not read a link to a folder.
	scan := func() {
		t.Helper()
		if _, err := w.library.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	checked := func(files, damaged int) {
		t.Helper()
		n, bad, err := w.library.CheckSound(context.Background())
		if err != nil || n != files || bad != damaged {
			t.Errorf("%d files checked, %d damaged, %v, want %d, %d", n, bad, err, files, damaged)
		}
		// Not kept means read again the next night.
		if done, all, err := w.library.Checked(); done != all || err != nil {
			t.Errorf("kept %d of %d, %v", done, all, err)
		}
	}

	scan()
	checked(3, 0)
	checked(0, 0)

	// The link stays as it is, the file behind it does not.
	w.cut(t, "A/1.flac")
	scan()
	checked(2, 2)
	checked(0, 0)
}

// A link out of the library whose target goes for a while, as on a drive that
// is not mounted, leaves the album as it was.
func TestScanLinkOutGone(t *testing.T) {
	w := newWorld(t)
	away := t.TempDir() + "/1.flac"
	testkit.Audio(t, away, model.Tags{"TITLE": {"One"}})
	if err := errors.Join(os.Mkdir(w.path("A"), 0o755), os.Symlink(away, w.path("A/1.flac"))); err != nil {
		t.Fatal(err)
	}
	scan := func(read int) {
		t.Helper()
		got, err := w.library.Scan(context.Background())
		if err != nil || got.Read != read {
			t.Errorf("got %+v %v, want %d read", got, err, read)
		}
		var title string
		if err := w.db.QueryRow("SELECT title FROM tracks").Scan(&title); err != nil || title != "One" {
			t.Errorf("title %q %v", title, err)
		}
	}
	scan(1)

	if err := os.Remove(away); err != nil {
		t.Fatal(err)
	}
	scan(0)
}
