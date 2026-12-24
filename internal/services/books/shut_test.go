package books

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// shutWorld has four books that were read. Then Ann/Sea and a disc of Ann/Fog are shut;
// Ann/Old goes and Ann/New comes, with a shut disc of Ann/Half, which was never read.
func shutWorld(t *testing.T) intake {
	t.Helper()
	w := newIntake(t)
	for file, title := range map[string]string{"Fog/CD1/1.mp3": "Fog", "Fog/CD2/2.mp3": "Fog", "Sea/a.m4b": "Sea", "Old/a.m4b": "Old", "../Bob/x/a.m4b": "Sun"} {
		testkit.Audio(t, w.annPath(file), model.Tags{"ALBUM": {title}, "ARTIST": {"Bob"}})
	}
	w.rescan(t)

	must(t, os.RemoveAll(w.annPath("Old")))
	for _, file := range []string{"New/a.m4b", "Half/CD1/1.mp3", "Half/CD2/1.mp3"} {
		testkit.Audio(t, w.annPath(file), model.Tags{"ALBUM": {strings.Split(file, "/")[0]}, "ARTIST": {"Ann"}})
	}
	for _, folder := range []string{"Fog/CD2", "Sea", "Half/CD2"} {
		testkit.Close(t, w.annPath(folder))
	}
	return w
}

func (w intake) folderNames(t *testing.T) string {
	t.Helper()
	cards, err := w.shelves[novels].Books.Cards()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, book := range cards {
		out = append(out, strings.TrimPrefix(book.Folder, "Ann/"))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// A scan reads on past the folders nobody may look into. A book in one, or with a
// disc that is one, stays as it was; one never read waits until it is whole.
func TestScanShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := shutWorld(t)
		for range 2 {
			w.rescan(t)
			if got := w.folderNames(t); got != "Bob/x Fog New Sea" {
				t.Error(got)
			}
			if shut, err := w.Shut(novels); err != nil || !slices.Equal(shut, model.Shut{"Ann/Fog/CD2", "Ann/Half/CD2", "Ann/Sea"}) || w.Partial(novels) {
				t.Errorf("%q %v", shut, err)
			}
			if fog, err := w.Book(novels, "Ann/Fog"); err != nil || fog.Audio != 2 {
				t.Errorf("%+v %v", fog, err)
			}
		}

		for _, folder := range []string{"Fog/CD2", "Sea", "Half/CD2"} {
			must(t, os.Chmod(w.annPath(folder), 0o755))
		}
		w.rescan(t)
		if shut, err := w.Shut(novels); err != nil || shut != nil || w.folderNames(t) != "Bob/x Fog Half New Sea" {
			t.Errorf("%q %v, %s", shut, err, w.folderNames(t))
		}
	})
}

// A book is moved unless a shut folder is at one of its two places; then it is told
// why. No other hint to move one that is touched, and none is lost.
func TestFoldersShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := shutWorld(t)
		testkit.Audio(t, w.annPath("z/a.m4b"), model.Tags{"ALBUM": {"Half"}, "ARTIST": {"Ann"}})
		w.rescan(t)
		w.holding(t)()
		fixes, left := w.offers(t)
		if len(fixes) != 1 || fixes[0].Folder != "Bob/x" {
			t.Errorf("%+v", fixes)
		}
		i := slices.IndexFunc(left, func(one FixSkip) bool { return one.Folder == "Ann/z" })
		if i < 0 || left[i].Why != fixShut || !slices.Equal(left[i].Files, []string{"Ann/Half/CD2"}) {
			t.Errorf("%+v", left)
		}
		hints, _, err := w.Hints(novels)
		if err != nil {
			t.Fatal(err)
		}
		if told := toldOf(hints); !strings.Contains(told, "Ann/z: "+string(model.BookHintFolder)) || !strings.Contains(told, "Bob/x: "+string(model.BookHintFolder)) {
			t.Error(told)
		}
	})
}

// With nothing left to see but shut folders a disk may be away: an error, as when
// the library itself is shut. Neither costs a book.
func TestScanAllShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newIntake(t)
		for _, folder := range []string{"Ann/A", "Bob/B"} {
			testkit.Audio(t, w.library()+"/"+folder+"/a.m4b", model.Tags{"ALBUM": {"A"}, "ARTIST": {"Ann"}})
		}
		w.rescan(t)
		must(t, os.RemoveAll(w.library()+"/Bob"))
		testkit.Close(t, w.library()+"/Ann")
		if _, err := w.Scan(t.Context(), novels, atOnce); !errors.Is(err, errEmpty) {
			t.Error(err)
		}
		testkit.Close(t, w.library())
		if _, err := w.Scan(t.Context(), novels, atOnce); err == nil {
			t.Error("no error")
		}
		if cards, err := w.shelves[novels].Books.Cards(); err != nil || len(cards) != 2 {
			t.Errorf("%d %v", len(cards), err)
		}
	})
}

// Files loose in the library itself lie in no folder that holds the shut one: each
// hint for them stays, and why they are not moved.
func TestLooseShut(t *testing.T) {
	for _, folder := range []string{"lost+found", "Ann/Sea"} {
		t.Run(folder, func(t *testing.T) {
			testkit.AsUser(t, func(t *testing.T) {
				w := newIntake(t)
				testkit.Audio(t, w.library()+"/a.m4b", model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
				must(t, os.MkdirAll(w.library()+"/"+folder, 0o755))
				told := func() (string, []FixSkip) {
					w.rescan(t)
					hints, _, err := w.Hints(novels)
					if err != nil {
						t.Fatal(err)
					}
					w.holding(t)()
					_, left := w.offers(t)
					return toldOf(hints), left
				}
				before, why := told()
				for _, kind := range []model.HintKind{model.BookHintNested, model.BookHintASIN, model.BookHintCover} {
					if !strings.Contains(before, string(kind)) {
						t.Fatalf("no %s: %s", kind, before)
					}
				}
				testkit.Close(t, w.library()+"/"+folder)
				if after, now := told(); after != before || !reflect.DeepEqual(now, why) {
					t.Errorf("%s: %+v, want %s: %+v", after, now, before, why)
				}
			})
		})
	}
}
