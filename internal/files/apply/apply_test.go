package apply_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

func place(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }

func copyStep() model.Step {
	return model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "a/track 1.flac"), To: place(model.RootLibrary, "X/Y/1.flac"),
		After: model.Tags{"TITLE": {"new"}}}
}

func TestReadOnlyWritesNothing(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	base := filepath.Dir(folders[model.RootInbox])
	before := testkit.Tree(t, base)

	w := apply.New(folders, apply.ReadOnly)
	if err := w.Do(copyStep()); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("do: %v", err)
	}
	if _, err := w.Lock(); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("lock: %v", err)
	}
	if after := testkit.Tree(t, base); !maps.Equal(before, after) {
		t.Error("files changed")
	}
}

func TestNeverOverwrites(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	there := filepath.Join(folders[model.RootLibrary], "X/Y/1.flac")
	testkit.Audio(t, there, model.Tags{"TITLE": {"mine"}})
	before := testkit.Tree(t, filepath.Dir(there))[there]

	w := apply.New(folders, apply.Writable)
	for _, kind := range []model.StepKind{model.StepCopy, model.StepMove} {
		step := copyStep()
		step.Kind = kind
		if err := w.Do(step); !errors.Is(err, apply.ErrExists) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if after := testkit.Tree(t, filepath.Dir(there))[there]; after != before {
		t.Error("the file there changed")
	}
}

func TestStaysInside(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	if err := os.Symlink(t.TempDir(), filepath.Join(folders[model.RootLibrary], "link")); err != nil {
		t.Fatal(err)
	}

	w := apply.New(folders, apply.Writable)
	for _, rel := range []string{"../out.flac", "/etc/out.flac", "link/out.flac", "link/new/out.flac"} {
		step := copyStep()
		step.To.Rel = rel
		if err := w.Do(step); !errors.Is(err, files.ErrOutside) {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

// Every format must give back exactly what was written, also several values
// and names only Kontor uses.
func TestTagsInEveryFormat(t *testing.T) {
	after := model.Tags{"TITLE": {"Ünï 曲"}, "ARTISTS": {"One", "Two"}, "TRACKNUMBER": {"3"}, "TRACKTOTAL": {"12"}, "DISCNUMBER": {"2"},
		"DATE": {"2018-05-04"}, "COMPILATION": {"1"}, "MUSICBRAINZ_ALBUMID": {"id"}, "RELEASECOUNTRY": {"JP"},
		"RELEASETYPE": {"album", "soundtrack"}, "MUSICBRAINZ_ALBUMCOMMENT": {"c"}, "COMMENT": nil}

	for _, ext := range testkit.Formats {
		folders := testkit.Folders(t)
		path := filepath.Join(folders[model.RootLibrary], "x"+ext)
		testkit.Audio(t, path, model.Tags{"TITLE": {"old"}, "COMMENT": {"gone"}, "OWN": {"stays"}})

		at := place(model.RootLibrary, "x"+ext)
		step := model.Step{Kind: model.StepTags, From: at, To: at, Before: model.Tags{"TITLE": {"old"}, "COMMENT": {"gone"}}, After: after}
		w := apply.New(folders, apply.Writable)
		if status, err := w.Status(step); status != apply.Before || err != nil {
			t.Errorf("%s: %s %v", ext, status, err)
		}
		if err := w.Do(step); err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if status, err := w.Status(step); status != apply.After || err != nil {
			t.Errorf("%s: %s %v", ext, status, err)
		}

		got, err := scan.Tags(path)
		if err != nil || !reflect.DeepEqual(got["OWN"], []string{"stays"}) {
			t.Errorf("%s: own tag lost: %v %v", ext, got, err)
		}
	}
}

// TagLib turns "title" into "TITLE": not what was asked for, so the file
// must stay as it is.
func TestWrongTagsNeverLand(t *testing.T) {
	folders := testkit.Folders(t)
	path := filepath.Join(folders[model.RootLibrary], "x.flac")
	testkit.Audio(t, path, model.Tags{"TITLE": {"old"}})
	before := testkit.Tree(t, path)

	at := place(model.RootLibrary, "x.flac")
	step := model.Step{Kind: model.StepTags, From: at, To: at, After: model.Tags{"title": {"new"}}}
	if err := apply.New(folders, apply.Writable).Do(step); !errors.Is(err, apply.ErrVerify) {
		t.Errorf("got %v", err)
	}
	if after := testkit.Tree(t, path); !maps.Equal(before, after) {
		t.Error("the file changed")
	}
}

func TestStatusNoticesOthers(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	w := apply.New(folders, apply.Writable)

	step := copyStep()
	step.Before = model.Tags{"TITLE": {"not this"}}
	if status, err := w.Status(step); status != apply.Foreign || err != nil {
		t.Errorf("other title: %s %v", status, err)
	}
	step.Before, step.Size = nil, 5
	if status, err := w.Status(step); status != apply.Foreign || err != nil {
		t.Errorf("other size: %s %v", status, err)
	}
	step.From.Rel = "a/none.flac"
	if status, err := w.Status(step); status != apply.Foreign || err != nil {
		t.Errorf("no file: %s %v", status, err)
	}
}
