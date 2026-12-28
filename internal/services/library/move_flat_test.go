package library_test

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"

	"kontor/internal/testkit"
)

// flatAlbum is two discs flat in one folder, with all that may lie beside them.
func flatAlbum(t *testing.T, folder string) *trip {
	t.Helper()
	w := travelBy(t, discRules(t))
	w.audio(t, folder+"/1.flac", tagsOf("Cy", "Big", "2004", "1", "1", "Left"))
	w.audio(t, folder+"/2.flac", tagsOf("Cy", "Big", "2004", "2", "1", "Right"))
	for _, name := range []string{"1.lrc", "2.txt", "cover.jpg", "rip.log", "rip.cue", "booklet.pdf", "disc2.png", "Scans/cover.jpg"} {
		w.put(t, folder+"/"+name)
	}
	w.scanned(t)
	w.protect(t, folder)
	return w
}

// flatMoved is flatAlbum where the rules want it: what an import places goes
// with the first disc, the rest above the discs.
var flatMoved = []string{
	"Cy/Big/Disc 01/01 - Left.flac", "Cy/Big/Disc 01/01 - Left.lrc", "Cy/Big/Disc 01/cover.jpg", "Cy/Big/Disc 01/rip.cue",
	"Cy/Big/Disc 01/rip.log", "Cy/Big/Disc 02/01 - Right.flac", "Cy/Big/Disc 02/01 - Right.txt",
	"Cy/Big/Scans/cover.jpg", "Cy/Big/booklet.pdf", "Cy/Big/disc2.png",
}

// flatFolders are a folder to leave and one that is named as wanted already.
var flatFolders = []string{"Cy/Old", "Cy/Big"}

func TestMoveFlatDiscsSides(t *testing.T) {
	for _, folder := range flatFolders {
		t.Run(folder, func(t *testing.T) {
			w := flatAlbum(t, folder)

			var targets []string
			for _, move := range w.preview(t).Moves {
				for _, f := range move.Files {
					targets = append(targets, move.To+"/"+f.To)
				}
			}
			want := flatMoved
			if folder == "Cy/Big" { // what stays is no target
				want = flatMoved[:7]
			}
			slices.Sort(targets)
			if !slices.Equal(targets, want) {
				t.Fatalf("preview %q", targets)
			}

			w.moveBack(t, flatMoved, []string{"Cy/Big/Disc 01", "Cy/Big/Disc 02"})
		})
	}
}

// Moved apart, the album lies where the rules want it.
func TestMoveFlatDiscsSettled(t *testing.T) {
	w := flatAlbum(t, "Cy/Old")
	if done := w.move(t); len(done.Skipped) > 0 {
		t.Fatalf("skipped %+v", done.Skipped)
	}
	if preview := w.preview(t); len(preview.Moves) > 0 || len(preview.Skipped) > 0 {
		t.Errorf("moves %+v %+v", preview.Moves, preview.Skipped)
	}
}

// What has no one disc keeps the album where it is.
func TestMoveFlatDiscsUnclear(t *testing.T) {
	w := travelBy(t, discRules(t))
	track := func(rel, album, disc, title string) {
		w.audio(t, rel, tagsOf("Cy", album, "2004", disc, "1", title))
	}
	track("unnumbered/1.flac", "Unnumbered", "", "One")
	track("unnumbered/2.flac", "Unnumbered", "2", "Two")
	// Lyrics of a track on each disc.
	track("shared/1.flac", "Shared", "1", "One")
	track("shared/1.mp3", "Shared", "2", "Two")
	w.put(t, "shared/1.lrc")
	// The place of the log is taken.
	track("taken/1.flac", "Taken", "1", "One")
	track("taken/2.flac", "Taken", "2", "Two")
	w.put(t, "taken/rip.log")
	w.put(t, "taken/Disc 01/rip.log")
	w.scanned(t)

	want := []string{"shared divided 1.lrc", "taken names Disc 01/rip.log", "unnumbered divided 1.flac"}
	if got := w.left(t); !slices.Equal(got, want) {
		t.Errorf("left %q, want %q", got, want)
	}
}

// flatSteps is the number of files flatAlbum moves out of its folder.
var flatSteps = map[string]int{"Cy/Old": 10, "Cy/Big": 7}

// An error at any step leaves the tree as it was.
func TestMoveFlatDiscsError(t *testing.T) {
	for folder, steps := range flatSteps {
		for at := range steps {
			t.Run(fmt.Sprint(folder, " ", at), func(t *testing.T) {
				w := flatAlbum(t, folder)
				before := w.state(t)
				w.before = func(n int) error {
					if n == at {
						return testkit.ErrFail
					}
					return nil
				}
				if done := w.move(t); len(done.Skipped) != 1 {
					t.Fatalf("skipped %+v", done.Skipped)
				}
				differ(t, w.state(t), before)
			})
		}
	}
}

// A crash before or after any step: the start finishes the album, and it can
// be taken back.
func TestMoveFlatDiscsCrash(t *testing.T) {
	for folder, steps := range flatSteps {
		for at := range steps {
			t.Run(fmt.Sprint(folder, " before ", at), func(t *testing.T) { crashMoving(t, folder, at, true) })
			t.Run(fmt.Sprint(folder, " after ", at), func(t *testing.T) { crashMoving(t, folder, at, false) })
		}
	}
}

func crashMoving(t *testing.T, folder string, at int, ahead bool) {
	w := flatAlbum(t, folder)
	before := w.state(t)
	died := make(chan struct{})
	die := func(n int) {
		if n == at {
			close(died)
			runtime.Goexit()
		}
	}
	if ahead {
		w.before = func(n int) error { die(n); return nil }
	} else {
		w.step = die
	}
	if err := w.library.AskRun(w.preview(t).ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-died:
	case <-time.After(editWait):
		t.Fatal("no such step")
	}

	w.before, w.step = nil, nil
	w.start(t)
	if left, err := w.library.Unfinished(); err != nil || left.Waiting != 0 {
		t.Fatalf("left %+v %v", left, err)
	}
	if got := w.files(t); !slices.Equal(got, flatMoved) {
		t.Errorf("files %q", got)
	}
	w.back(t, 1)
	differ(t, w.state(t), before)
}
