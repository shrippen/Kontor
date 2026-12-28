package bookcare

import (
	"maps"
	"os"
	"testing"

	"kontor/internal/testkit"
)

// A run moved A, with a folder of its own, and B. Then a folder is shut. Only A stays,
// with that folder as the reason, and still counts. With the right given it goes back.
func TestBackShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for name, c := range map[string]struct {
			folder string // below Ann, made if it is not there
			mode   os.FileMode
			want   string // what the run says of the book
		}{
			"the book":               {"A", 0, "A shut Ann/A |"},
			"the book, listed":       {"A", 0o444, "A shut Ann/A |"},
			"the book, entered":      {"A", 0o111, "A shut Ann/A |"},
			"a part of it":           {"A/more", 0, "A shut Ann/A/more |"},
			"a part of it, listed":   {"A/more", 0o444, "A shut Ann/A/more |"},
			"a new folder in it":     {"A/new", 0, "A shut Ann/A/new |"},
			"the way":                {"S", 0, "A shut Ann/S |"},
			"the way, listed":        {"S", 0o444, "A shut Ann/S |"},
			"the old place":          {"S/[A]", 0, "A shut Ann/S/[A] |"},
			"a folder in it":         {"S/[A]/more", 0, "A shut Ann/S/[A]/more |"},
			"a folder in it, listed": {"S/[A]/more", 0o444, "A shut Ann/S/[A]/more |"},
		} {
			t.Run(name, func(t *testing.T) {
				w := sound(t, map[string]audio{"Ann/S/[A]/a.m4b": {"A", "Ann"}, "Ann/[B]/a.m4b": {"B", "Ann"}}, "Ann/S/[A]/more/x.jpg")
				before := testkit.Tree(t, w.library())
				w.inTurn(t, [][]string{{"Ann/S/[A]", "Ann/[B]"}})
				stand, err := w.Back(novels, 1)
				must(t, err)

				must(t, os.MkdirAll(w.annPath(c.folder), 0o755))
				testkit.Close(t, w.annPath(c.folder))
				must(t, os.Chmod(w.annPath(c.folder), c.mode))
				w.rescan(t)
				if now, err := w.Back(novels, 1); err != nil || len(now) != len(stand) {
					t.Errorf("%+v %v, had %+v", now, err, stand)
				}
				w.back(t, 1)
				now, err := w.Fixing(novels)
				if err != nil || now.Err != "" || now.Done != 1 || len(now.Skipped) != 1 || toldBack(now.Skipped[0]) != c.want {
					t.Errorf("%+v %v", now, err)
				}
				must(t, os.Chmod(w.annPath(c.folder), 0o755))
				if got := w.back(t, 1); got != "1 of 1" {
					t.Error("the advice did not help:", got)
				}
				if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) && c.folder != "A/new" {
					t.Errorf("%v, want %v", got, before)
				}
			})
		}
	})
}

// If the folder of the author is shut, that is the one to name, not those in it.
func TestBackShutAuthor(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for _, mode := range []os.FileMode{0, 0o444} {
			t.Run(mode.String(), func(t *testing.T) {
				w, _ := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
				testkit.Close(t, w.annPath("."))
				must(t, os.Chmod(w.annPath("."), mode))
				w.back(t, 1)
				now, err := w.Fixing(novels)
				if err != nil || len(now.Skipped) != 2 || toldBack(now.Skipped[0]) != "B shut Ann |" || toldBack(now.Skipped[1]) != "A shut Ann |" {
					t.Errorf("%+v %v", now, err)
				}
			})
		}
	})
}

// A folder that may only be listed holds back no book beside it, if it is empty or what
// it has is no book's.
func TestMoveBesideListed(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for name, c := range map[string]struct {
			folder, file string
			held         int // books
		}{
			"of the system":         {"@eaDir", "x.jpg", 0},
			"folders of the system": {"@eaDir", "a.m4b/x.jpg", 0},
			"empty":                 {"empty", "", 0},
			"a file of nobody":      {"more", ".DS_Store", 0},
			"a file":                {"more", "x.jpg", 2},
			"a folder in it":        {"more", "in/.DS_Store", 2},
			"empty, a new place":    {"A", "", 1},
		} {
			t.Run(name, func(t *testing.T) {
				w := sound(t, map[string]audio{"Ann/[A]/a.m4b": {"A", "Ann"}, "Ann/[B]/a.m4b": {"B", "Ann"}})
				must(t, os.MkdirAll(w.annPath(c.folder), 0o755))
				if c.file != "" {
					must(t, w.loose(c.folder+"/"+c.file))
				}
				testkit.Close(t, w.annPath(c.folder))
				must(t, os.Chmod(w.annPath(c.folder), 0o444))
				fixes, left := w.offers(t)
				if held := len(left); held != c.held || len(fixes)+len(left) != 2 {
					t.Errorf("%+v, left %+v", fixes, left)
				}
			})
		}
	})
}

// What later changes left is no less known when it is shut: the warning stays.
func TestBackShutNewer(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := sound(t, map[string]audio{"Ann/S/l.m4b": {"Loose", "Ann"}, "Ann/S/[A]/a.m4b": {"A", "Ann"}})
		w.inTurn(t, [][]string{{"Ann/S/[A]"}, {"Ann/S"}})
		stand, err := w.Back(novels, 1)
		must(t, err)
		newer := w.newer(t, stand)
		for _, folder := range []string{"Loose", "S"} {
			must(t, os.MkdirAll(w.annPath(folder), 0o755))
			testkit.Close(t, w.annPath(folder))
			w.rescan(t)
			if got := w.newer(t, stand); newer == 0 || got != newer {
				t.Errorf("%s: %d, want %d", folder, got, newer)
			}
		}
		if got := w.back(t, 2); got != "0 of 1, Loose shut" {
			t.Error(got)
		}
	})
}

// A text goes back into a shut folder no more than a book, nor from a file nobody may
// read, which is not told as altered.
func TestBackShutText(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w, begin := wrong(t, map[string]string{"A": "A", "B": "B", "C": "C", "D": "D"})
		begin()
		for _, name := range []string{"A", "B", "C", "D"} {
			write(t, w.annPath(name+"/desc.txt"), "M\xfcller")
		}
		w.rescan(t)
		must(t, w.AskTexts(novels, w.picks(t)))
		if got := w.ended(t); got != "4 of 4" {
			t.Fatal(got)
		}
		testkit.Close(t, w.annPath("A"))
		testkit.Close(t, w.annPath("B"))
		must(t, os.Chmod(w.annPath("B"), 0o444))
		must(t, os.Chmod(w.annPath("C/desc.txt"), 0))
		if got := w.back(t, 1); got != "1 of 4, C failed, B shut, A shut" {
			t.Error(got)
		}
		for _, name := range []string{"A", "B", "C/desc.txt"} {
			must(t, os.Chmod(w.annPath(name), 0o755))
		}
		if got := w.back(t, 1); got != "3 of 3" {
			t.Error("the advice did not help:", got)
		}
	})
}
