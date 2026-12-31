package bookcare

// What a run over many books promises when it does not go through at once.
// albumcare/run_guards_test.go asks the same of a run over many albums.

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

var three = []string{"A", "B", "C"}

// umlauts are three books whose desc.txt is not in UTF-8.
func umlauts(t *testing.T) intake {
	t.Helper()
	w := newIntake(t)
	for _, title := range three {
		testkit.Audio(t, w.annPath(title+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(title+"/desc.txt"), "M\xfcller")
	}
	w.rescan(t)
	return w
}

// started is the program as it starts, its library read, the runs not served.
func (w *intake) started(t *testing.T) *jobs.Queue {
	t.Helper()
	_, fixes := w.keeping(t)
	w.rescan(t)
	return fixes
}

// saved are the books whose text is in UTF-8.
func (w intake) saved(t *testing.T) (out []string) {
	t.Helper()
	for _, title := range three {
		text, err := os.ReadFile(w.annPath(title + "/desc.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(text) == "Müller" {
			out = append(out, title)
		}
	}
	return out
}

// changesStored counts the changes of the library, in whatever state.
func (w intake) changesStored(t *testing.T) (n int) {
	t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM changes WHERE library = ?", novels).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// writtenOnce fails unless each of these books, and no other, has one change of
// the run, and nothing else was ever stored.
func (w intake) writtenOnce(t *testing.T, run int64, titles ...string) {
	t.Helper()
	stand, err := repos.NewChanges(w.db).Of(novels).OfRun(run)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range stand {
		got = append(got, filepath.Base(one.Folder))
	}
	slices.Sort(got)
	if all := w.changesStored(t); !slices.Equal(got, titles) || all != len(titles) {
		t.Errorf("changes of run %d: %v, %d stored", run, got, all)
	}
	if saved := w.saved(t); !slices.Equal(saved, titles) {
		t.Errorf("written: %v", saved)
	}
}

// allBack takes the whole run back, in a program started anew, and fails unless
// the files are as before.
func (w intake) allBack(t *testing.T, run int64, before map[string]string) {
	t.Helper()
	serving(t, w.started(t))
	if err := w.AskBack(novels, run); err != nil {
		t.Fatal(err)
	}
	w.ended(t)
	if got := w.tree(t, novels, model.RootLibrary); !maps.Equal(got, before) {
		t.Errorf("after taking back: %v", got)
	}
}

// toldRun is how the last run ended.
func (w intake) toldRun(t *testing.T) string {
	t.Helper()
	out := w.ended(t)
	if now, _ := w.Fixing(novels); now.Err != "" {
		out += ", ended"
	}
	return out
}

// askTexts queues saving all three and returns the number of the run.
func (w intake) askTexts(t *testing.T) int64 {
	t.Helper()
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	now, err := w.Fixing(novels)
	if err != nil {
		t.Fatal(err)
	}
	return now.Run
}

// A stop by the owner keeps what is done, the book at work with it, leaves the
// rest, and is not gone on with after a restart.
func TestRunStopKeepsRest(t *testing.T) {
	w := umlauts(t)
	before := w.tree(t, novels, model.RootLibrary)
	serving(t, w.started(t))
	seen := 0
	w.changes[novels].Guard(func(model.Change) error {
		if seen++; seen == 2 {
			w.StopFix(novels)
		}
		return nil
	})
	run := w.askTexts(t)
	if got := w.toldRun(t); got != "2 of 3" {
		t.Error(got)
	}
	w.writtenOnce(t, run, "A", "B")
	w.noJobs(t)

	resumed(t, w.started(t))
	w.writtenOnce(t, run, "A", "B")
	w.allBack(t, run, before)
}

// A run the program ended before it began writes all under its number; a book
// that changed meanwhile is left out and holds up no other.
func TestRunCutBeforeBegun(t *testing.T) {
	for name, one := range map[string]struct {
		while   func(w intake)
		want    string
		written []string
	}{
		"all as shown": {while: func(intake) {}, want: "3 of 3", written: three},
		"one changed": {
			while:   func(w intake) { write(t, w.annPath("B/desc.txt"), "\xe4") },
			want:    "2 of 3, B changed",
			written: []string{"A", "C"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := umlauts(t)
			fixes := w.started(t)
			var run int64
			unbegun(t, fixes, func() error {
				run = w.askTexts(t)
				return nil
			})
			one.while(w)
			before := w.tree(t, novels, model.RootLibrary)

			resumed(t, w.started(t))
			if now, err := w.Fixing(novels); err != nil || w.toldRun(t) != one.want || now.Run != run {
				t.Errorf("%+v %v", now, err)
			}
			w.writtenOnce(t, run, one.written...)
			w.allBack(t, run, before)
		})
	}
}

// exiting is a writer at whose step the program dies: the job ends without a
// word, as with a crash.
type exiting struct {
	*testkit.Failing
	died chan struct{}
}

func (e exiting) Do(step model.Step) error {
	defer func() {
		if recover() != nil {
			close(e.died)
			runtime.Goexit()
		}
	}()
	return e.Failing.Do(step)
}

// servedToDeath serves a queue whose worker a job may end with Goexit.
func servedToDeath(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue.Serve(ctx)
	}()
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() { cancel(); <-done })
}

// The program dies at any step of a change, of the first book or a later one:
// after the repair the run goes on under its number, writes no book twice and
// is one to take back.
func TestRunCrashInAChange(t *testing.T) {
	const steps = 4 // two of each of the first two books
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range steps {
			t.Run(fmt.Sprint(how, " at ", at), func(t *testing.T) {
				w := umlauts(t)
				before := w.tree(t, novels, model.RootLibrary)
				folders := w.folders[novels]
				died := make(chan struct{})
				failing := &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: at, How: how}
				w.use(novels, exiting{failing, died})
				servedToDeath(t, w.started(t))
				run := w.askTexts(t)
				select {
				case <-died:
				case <-time.After(30 * time.Second):
					t.Fatal("no such step")
				}

				w.use(novels, apply.New(folders, apply.Writable))
				fixes := w.started(t)
				if err := w.changes[novels].Repair(); err != nil {
					t.Fatal(err)
				}
				resumed(t, fixes)
				if now, err := w.Fixing(novels); err != nil || w.toldRun(t) != "3 of 3" || now.Run != run {
					t.Errorf("%+v %v", now, err)
				}
				w.writtenOnce(t, run, three...)
				w.allBack(t, run, before)
			})
		}
	}
}

// unmount takes the mark of the library away, as an empty mount point has none.
func (w intake) unmount(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(w.folders[novels][model.RootLibrary], scan.MarkName)); err != nil {
		t.Error(err)
	}
}

// The library goes away, or turns read-only, under a change: the run ends
// there and no book is blamed. Seen before the next change, none is left
// behind; told by the change itself, that one stays planned.
func TestRunUnwritable(t *testing.T) {
	for name, one := range map[string]struct {
		at     int
		act    func(t *testing.T, w intake) error
		stored int // changes stored beside the first
	}{
		// Seen before the next change is stored.
		"not mounted": {at: 1, act: func(t *testing.T, w intake) error { w.unmount(t); return nil }},
		// Told by the change itself, which is stored then.
		"read-only": {at: 2, act: func(*testing.T, intake) error { return apply.ErrReadOnly }, stored: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := umlauts(t)
			serving(t, w.started(t))
			seen := 0
			w.changes[novels].Guard(func(model.Change) error {
				if seen++; seen != one.at {
					return nil
				}
				return one.act(t, w)
			})
			w.askTexts(t)
			if got := w.toldRun(t); got != "1 of 3, ended" {
				t.Error(got)
			}
			if saved := w.saved(t); !slices.Equal(saved, three[:1]) {
				t.Errorf("written: %v", saved)
			}
			if n := w.changesStored(t); n != 1+one.stored {
				t.Errorf("%d changes stored", n)
			}
			w.noJobs(t)
		})
	}
}

// A run that comes back to a library that cannot be written ends at once and is
// forgotten.
func TestRunBackUnwritable(t *testing.T) {
	for name, one := range map[string]struct {
		before, after func(t *testing.T, w intake) // the start of the program
	}{
		// Gone once the library was read.
		"not mounted": {after: func(t *testing.T, w intake) { w.unmount(t) }},
		"read-only": {before: func(_ *testing.T, w intake) {
			w.use(novels, apply.New(w.folders[novels], apply.ReadOnly))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := umlauts(t)
			fixes := w.started(t)
			unbegun(t, fixes, func() error {
				w.askTexts(t)
				return nil
			})
			if one.before != nil {
				one.before(t, w)
			}
			fixes = w.started(t)
			if one.after != nil {
				one.after(t, w)
			}

			resumed(t, fixes)
			if got := w.toldRun(t); got != "0 of 3, ended" {
				t.Error(got)
			}
			if saved := w.saved(t); len(saved) != 0 || w.changesStored(t) != 0 {
				t.Errorf("written: %v, %d changes", saved, w.changesStored(t))
			}
			w.noJobs(t)
		})
	}
}

// A run that moves folders finds a book it moved by the folder it came from: it
// is not moved again, also when the owner took it back meanwhile.
func TestMoveRunOutlivesRestart(t *testing.T) {
	for name, one := range map[string]struct {
		takenBack bool
		stands    int
		stored    int // an undo is stored too
	}{
		"as it is":   {stands: 3, stored: 3},
		"taken back": {takenBack: true, stands: 2, stored: 4},
	} {
		t.Run(name, func(t *testing.T) {
			w, begin := wrong(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C"})
			begin()
			cut, over := serving(t, w.started(t))
			w.changes[novels].Guard(func(model.Change) error { cut(); return nil })
			picks, _, _ := w.moves(t)
			if err := w.AskFolders(novels, picks); err != nil {
				t.Fatal(err)
			}
			over()

			log := repos.NewChanges(w.db).Of(novels)
			stand, err := log.OfRun(1)
			if err != nil || len(stand) != 1 {
				t.Fatal(stand, err)
			}
			fixes := w.started(t)
			if one.takenBack {
				if _, err := w.changes[novels].Undo(stand[0].ID); err != nil {
					t.Fatal(err)
				}
				w.rescan(t)
			}
			resumed(t, fixes)
			if got := w.toldRun(t); got != "3 of 3" {
				t.Error(got)
			}
			after, err := log.OfRun(1)
			if err != nil || len(after) != one.stands || w.changesStored(t) != one.stored {
				t.Errorf("standing: %+v, %d stored, %v", after, w.changesStored(t), err)
			}
			if _, err := os.Stat(w.annPath("[A]")); (err == nil) != one.takenBack {
				t.Error("the old folder of A:", err)
			}
		})
	}
}
