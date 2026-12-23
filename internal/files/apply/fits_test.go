package apply_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// oddM4A makes an MP4 file "x"+ext in the inbox with a tag of its own. TagLib writes
// the name; named, of the same length, takes its place in the file, and kind
// that of the type of its value: 1 is text.
func oddM4A(t *testing.T, folders files.Folders, ext, written, named string, kind byte) {
	t.Helper()
	path := filepath.Join(folders[model.RootInbox], "x"+ext)
	testkit.Audio(t, path, model.Tags{written: {"hello"}, "TITLE": {"One"}})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, []byte(written))
	if len(written) != len(named) || bytes.Count(data, []byte(written)) != 1 {
		t.Fatalf("%q cannot become %q", written, named)
	}
	copy(data[at:], named)
	typed := at + len(named) + len("sizedata") + 3
	if data[typed] != 1 {
		t.Fatalf("%q: no text", written)
	}
	data[typed] = kind
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TagLib doubles, renames or empties some tags of an M4A file that nobody
// asked it to change: such a file is left alone.
func TestOddTagsM4A(t *testing.T) {
	const text = 1
	genre, id := model.Tags{"GENRE": {"Folk"}}, model.Tags{"MUSICBRAINZ_ALBUMID": {"new"}}
	for name, c := range map[string]struct {
		written, named string
		kind           byte
		tags           model.Tags
		want           error
	}{
		"small letters":          {"ITUNNORM", "iTunNORM", text, genre, apply.ErrOdd},
		"latin-1":                {"GROXE", "Gr\xf6\xdfe", text, genre, apply.ErrOdd},
		"utf-8":                  {"GROXXSE", "Gr\u00f6\u00dfe", text, genre, apply.ErrOdd},
		"no text":                {"TEXT0", "TEXT0", 0, genre, apply.ErrOdd},
		"a number":               {"TEXT0", "TEXT0", 21, genre, apply.ErrOdd},
		"other name":             {"XUSICBRAINZ_ALBUMID", "MUSICBRAINZ_ALBUMID", text, genre, apply.ErrOdd},
		"other name, changed":    {"XUSICBRAINZ_ALBUMID", "MUSICBRAINZ_ALBUMID", text, id, apply.ErrOdd},
		"small letters, changed": {"MOOD2", "Mood2", text, model.Tags{"MOOD2": {"new"}}, apply.ErrOdd},
		"capitals":               {"MOOD2", "MOOD2", text, genre, nil},
		"capitals, changed":      {"MOOD2", "MOOD2", text, model.Tags{"MOOD2": {"a", "b"}}, nil},
		"capitals, removed":      {"MOOD2", "MOOD2", text, model.Tags{"MOOD2": {}}, nil},
		"small letters, removed": {"MOOD2", "Mood2", text, model.Tags{"MOOD2": {}}, apply.ErrOdd},
		"capital umlaut":         {"GROXE", "GR\u00d6E", text, genre, apply.ErrOdd},
		"no text, changed":       {"TEXT0", "TEXT0", 0, model.Tags{"TEXT0": {"new"}}, nil},
		"space":                  {"MOOD2", "MOO 2", text, genre, nil},
		"colon":                  {"MOOD X", "MOOD:2", text, genre, apply.ErrOdd},
	} {
		for _, ext := range []string{".m4a", ".m4b"} {
			folders := testkit.Folders(t)
			oddM4A(t, folders, ext, c.written, c.named, c.kind)
			step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), After: c.tags}
			writer := apply.New(folders, apply.Writable)
			// The preview must know before what the writing finds out.
			var unfit *apply.UnfitError
			if err := writer.Fits(step.From, c.tags); errors.As(err, &unfit) != (c.want != nil) || (err != nil) != (c.want != nil) {
				t.Errorf("%s, %s: fits: %v, want %v", ext, name, err, c.want)
			}
			if err := writer.Do(step); !errors.Is(err, c.want) {
				t.Errorf("%s, %s: %v, want %v", ext, name, err, c.want)
			}
		}
	}
}

// A format whose sound cannot be checked is told before the writing; those
// there is a sample of can be written.
func TestFitsFormats(t *testing.T) {
	folders := testkit.Folders(t)
	writer := apply.New(folders, apply.Writable)
	for _, ext := range []string{".ape", ".wv", ".MPC"} {
		var unfit *apply.UnfitError
		if err := writer.Fits(place(model.RootLibrary, "x"+ext), nil); !errors.As(err, &unfit) || unfit.Tag != "" || unfit.File != "x"+ext {
			t.Errorf("%s: %v", ext, err)
		}
	}
	for _, ext := range testkit.Formats {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "x"+ext), model.Tags{"TITLE": {"One"}})
		if err := writer.Fits(place(model.RootLibrary, "x"+ext), model.Tags{"GENRE": {"Folk"}}); err != nil {
			t.Errorf("%s: %v", ext, err)
		}
	}
}
