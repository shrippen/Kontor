package apply_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A copy without pictures holds none, whatever the format (E-18, C-01).
func TestDropImagesEveryFormat(t *testing.T) {
	for _, ext := range testkit.Formats {
		folders := testkit.Folders(t)
		path := filepath.Join(folders[model.RootInbox], "x"+ext)
		testkit.Audio(t, path, model.Tags{"TITLE": {"One"}, "ALBUM": {"Fog"}})
		testkit.Pictures(t, path, 2)

		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), Images: model.ImagesDrop}
		if err := apply.New(folders, apply.Writable).Do(step); err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if left := imagesIn(t, filepath.Join(folders[model.RootLibrary], "x"+ext)); left != 0 {
			t.Errorf("%s: %d pictures left", ext, left)
		}
	}
}

// TagLib writes all of an M4A tag to take the picture out, and loses some
// tags on the way: such a file is refused, before and while writing.
func TestDropImagesOddM4A(t *testing.T) {
	for name, c := range map[string]struct{ written, named string }{
		"colon":   {"MOOD X", "MOOD:2"},
		"latin-1": {"GROXE", "Gr\xf6\xdfe"},
	} {
		folders := testkit.Folders(t)
		path := filepath.Join(folders[model.RootInbox], "x.m4a")
		testkit.Audio(t, path, model.Tags{c.written: {"hello"}, "TITLE": {"One"}})
		testkit.Pictures(t, path, 1)

		// Renamed once the picture is in: writing it would lose the tag too.
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		copy(data[bytes.Index(data, []byte(c.written)):], c.named)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}

		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.m4a"), To: place(model.RootLibrary, "x.m4a"), Images: model.ImagesDrop}
		w := apply.New(folders, apply.Writable)
		var unfit *apply.UnfitError
		if err := w.FitsBare(step.From, nil); !errors.As(err, &unfit) {
			t.Errorf("%s: fits: %v", name, err)
		}
		if err := w.Do(step); !errors.Is(err, apply.ErrOdd) {
			t.Errorf("%s: written: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "x.m4a")); err == nil {
			t.Errorf("%s: a file landed", name)
		}
	}
}
