package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// oddOnes put a pipe into a folder, in ways its list of files does not show
// too, and return how the owner gets rid of it.
var oddOnes = map[string]func(t *testing.T, dir string) (name string, takeOut func()){
	"visible": func(t *testing.T, dir string) (string, func()) { return hiddenPipe(t, dir, "02.flac") },
	"hidden":  func(t *testing.T, dir string) (string, func()) { return hiddenPipe(t, dir, ".sync/ctl") },
	"link": func(t *testing.T, dir string) (string, func()) {
		target := filepath.Join(t.TempDir(), "target")
		testkit.Pipe(t, target)
		must(t, os.Symlink(target, filepath.Join(dir, "note.txt")))
		return "note.txt", func() {
			must(t, os.Remove(target))
			must(t, os.WriteFile(target, nil, 0o644))
		}
	},
}

func hiddenPipe(t *testing.T, dir, name string) (string, func()) {
	t.Helper()
	path := filepath.Join(dir, name)
	testkit.Pipe(t, path)
	return name, func() { must(t, os.Remove(path)) }
}

// The problem goes with the pipe, in every lane; until then the folder counts
// as not checked.
func TestPipeTakenOut(t *testing.T) {
	for kind, put := range oddOnes {
		for _, lane := range []string{"auto", "preview", "prepare", "bootleg"} {
			t.Run(kind+"/"+lane, func(t *testing.T) {
				w := newWait(t, lane+"/A")
				name, takeOut := put(t, w.inInbox(lane+"/A"))
				testkit.Within(t, func() {
					w.pass(t, quietNow())
					w.pass(t, quietNow())
				})
				row := w.row(t, lane+"/A")
				if (Result{Found: row}).Odd() != name || row.Damaged != nil {
					t.Fatalf("problem %q, damaged %v", row.Problem, row.Damaged)
				}

				takeOut()
				testkit.Within(t, func() { w.pass(t, quietNow()) })
				row = w.row(t, lane+"/A")
				if (Result{Found: row}).Odd() != "" || row.Damaged == nil {
					t.Errorf("after: problem %q, damaged %v", row.Problem, row.Damaged)
				}
			})
		}
	}
}

// A cut file beside a pipe is not imported once the pipe is gone, whether the
// owner asks for a new search or not.
func TestCutBesidePipe(t *testing.T) {
	for _, kind := range []string{"hidden", "link"} {
		for _, asked := range []bool{false, true} {
			w := fogWorld(t, "auto/Fog", true)
			track := w.inInbox("auto/Fog/01.flac")
			info, err := os.Stat(track)
			must(t, err)
			must(t, os.Truncate(track, info.Size()-100))
			_, takeOut := oddOnes[kind](t, w.inInbox("auto/Fog"))
			testkit.Within(t, func() { w.pass(t, quietNow()) })

			takeOut()
			testkit.Within(t, func() {
				if asked {
					must(t, w.searchLocked(context.Background(), w.row(t, "auto/Fog")))
				}
				w.pass(t, quietNow())
				w.pass(t, quietNow())
			})
			row := w.row(t, "auto/Fog")
			if w.audioIn(t) != 0 || len(row.Damaged) != 1 {
				t.Errorf("%s, asked %v: %d imported, problem %q, damaged %v", kind, asked, w.audioIn(t), row.Problem, row.Damaged)
			}
		}
	}
}

// A hidden pipe that came after the search is told by the import, and lifted
// like any other.
func TestPipeFoundByImport(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	name, takeOut := oddOnes["hidden"](t, w.inInbox("auto/Fog"))
	testkit.Within(t, func() { w.pass(t, quietNow()) })

	row := w.row(t, "auto/Fog")
	if (Result{Found: row}).Odd() != name || row.Damaged != nil || w.audioIn(t) != 0 {
		t.Fatalf("problem %q, damaged %v, %d imported", row.Problem, row.Damaged, w.audioIn(t))
	}
	takeOut()
	testkit.Within(t, func() {
		w.pass(t, quietNow())
		w.pass(t, quietNow())
	})
	if w.audioIn(t) != 1 {
		t.Errorf("not imported: %+v", w.row(t, "auto/Fog"))
	}
}

// What was kept of a bootleg with a pipe says so each time.
func TestBootlegPipeSaidAgain(t *testing.T) {
	w := newWait(t, "bootleg/A")
	testkit.Pipe(t, w.inInbox("bootleg/A/02.flac"))
	unit := model.Found{Folder: "bootleg/A"}
	testkit.Within(t, func() {
		for range 2 {
			if err := w.readBootleg(unit); !errors.As(err, new(*scan.OddError)) {
				t.Errorf("got %v", err)
			}
		}
	})
}

// A bootleg read again with a pipe in it, as after a restart, says so, and
// gets its names back once the pipe is gone.
func TestBootlegPipeReadAgain(t *testing.T) {
	w := newWait(t, "bootleg/A")
	testkit.Within(t, func() { w.pass(t, quietNow()) })
	name, takeOut := oddOnes["hidden"](t, w.inInbox("bootleg/A"))
	w.bootlegs.by = nil
	testkit.Within(t, func() { w.pass(t, quietNow()) })
	if row := (Result{Found: w.row(t, "bootleg/A")}); row.Odd() != name {
		t.Errorf("problem %q", row.Problem)
	}

	takeOut()
	testkit.Within(t, func() { w.pass(t, quietNow()) })
	read, _ := w.asRead(w.row(t, "bootleg/A"))
	if row := w.row(t, "bootleg/A"); row.Problem != "" || read.names.Title == "" {
		t.Errorf("after: problem %q, names %+v", row.Problem, read.names)
	}
}

// A search asked for after the pipe is gone searches, and its row holds for a
// preview.
func TestSearchAskedAfterPipe(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	_, takeOut := oddOnes["link"](t, w.inInbox("preview/Fog"))
	testkit.Within(t, func() { w.pass(t, quietNow()) })

	takeOut()
	testkit.Within(t, func() { must(t, w.searchLocked(context.Background(), w.row(t, "preview/Fog"))) })
	current, err := w.holding(context.Background())
	must(t, err)
	row := w.row(t, "preview/Fog")
	if len(row.Candidates) == 0 || row.Damaged == nil || !same(row, current["preview/Fog"]) {
		t.Errorf("problem %q, %d releases, damaged %v, changed %v", row.Problem, len(row.Candidates), row.Damaged, row.Changed)
	}
}

// The cover is read at once when the pipe is gone, not after its wait.
func TestCoverAfterPipe(t *testing.T) {
	w := newCovers(t, "preview/A")
	w.file(t, "preview/A/cover.png", plain(t, red, 8))
	_, takeOut := oddOnes["hidden"](t, w.inInbox("preview/A"))
	now := quietNow()
	testkit.Within(t, func() {
		for range 8 {
			w.pass(t, now)
			now = now.Add(3 * time.Hour)
		}
	})

	takeOut()
	testkit.Within(t, func() { w.pass(t, now) })
	if got := w.hue(t, "preview/A"); got != "red" {
		t.Errorf("cover %q", got)
	}
}
