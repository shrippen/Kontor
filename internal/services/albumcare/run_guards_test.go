package albumcare_test

// What a run over many albums promises when it does not go through at once.
// bookcare/run_guards_test.go asks the same of a run over many books.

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
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

var three = []string{"Ann/A", "Ann/B", "Ann/C"}

// threeAlbums are picked and ready to get a MOOD; before are their files.
func threeAlbums(t *testing.T) (w world, before map[string]string) {
	t.Helper()
	w = editable(t)
	for _, folder := range three {
		w.audio(t, folder+"/1.flac", model.Tags{"ALBUM": {folder}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	}
	w.scan(t, library.Result{Albums: len(three), Read: len(three)})
	if err := w.library.Pick(three, library.PickAlbums); err != nil {
		t.Fatal(err)
	}
	return w, w.musicTree(t)
}

func (w world) musicTree(t *testing.T) map[string]string {
	t.Helper()
	return testkit.Tree(t, w.folders[model.RootLibrary])
}

// writtenOnce fails unless each of these albums, and no other, has one change
// of the run, and nothing else was ever stored.
func (w world) writtenOnce(t *testing.T, run int64, folders ...string) {
	t.Helper()
	stand, err := repos.NewChanges(w.db).OfRun(run)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, one := range stand {
		got = append(got, one.Folder)
	}
	slices.Sort(got)
	if all := w.count(t, "changes"); !slices.Equal(got, folders) || all != len(folders) {
		t.Errorf("changes of run %d: %v, %d stored", run, got, all)
	}
	if moody := w.moody(t, three); !slices.Equal(moody, folders) {
		t.Errorf("written: %v", moody)
	}
}

// allBack takes the whole run back, in a program started anew, and fails unless
// the files are as before.
func (w world) allBack(t *testing.T, run int64, before map[string]string) {
	t.Helper()
	s := w.started(t)
	cuttable(t, s.runs)
	if err := s.library.AskBack(run); err != nil {
		t.Fatal(err)
	}
	ran(t, s.library, s.runs)
	if !maps.Equal(w.musicTree(t), before) {
		t.Errorf("after taking back: %v", w.musicTree(t))
	}
}

// ran waits for the run and tells how it ended.
func ran(t *testing.T, s suite, queue *jobs.Queue) string {
	t.Helper()
	for deadline := time.Now().Add(editWait); len(queue.List()) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run does not end")
		}
	}
	return told(s.Many())
}

func told(now albumcare.Many) string {
	out := fmt.Sprintf("%d of %d", now.Done, now.Total)
	for _, one := range now.Skipped {
		out += fmt.Sprintf(", %s %s", one.Folder, one.Why)
	}
	if now.Stopped {
		out += ", stopped"
	}
	if now.Err != "" {
		out += ", ended"
	}
	return out
}

// askMood queues writing the MOOD and returns the number of the run.
func (w world) askMood(t *testing.T) int64 {
	t.Helper()
	if err := w.library.AskRun(w.wishMood(t).ID); err != nil {
		t.Fatal(err)
	}
	return w.library.Many().Run
}

// A stop by the owner keeps what is done, the album at work with it, leaves the
// rest, and is not gone on with after a restart.
func TestRunStopKeepsRest(t *testing.T) {
	w, before := threeAlbums(t)
	queue := w.runs(t)
	cuttable(t, queue)
	w.atChange(2, func() error { w.library.StopRun(); return nil })
	run := w.askMood(t)
	if got := ran(t, w.library, queue); got != "2 of 3, stopped" {
		t.Error(got)
	}
	w.writtenOnce(t, run, "Ann/A", "Ann/B")
	if n := w.count(t, "jobs"); n != 0 {
		t.Errorf("%d jobs left", n)
	}

	w.changes.Guard(func(model.Change) error { return nil })
	again := w.started(t)
	restored(t, again.runs)
	drain(t, again.runs)
	w.writtenOnce(t, run, "Ann/A", "Ann/B")
	w.allBack(t, run, before)
}

// A run the program ended before it began writes all under its number; an album
// that changed meanwhile is left out and holds up no other.
func TestRunCutBeforeBegun(t *testing.T) {
	for name, one := range map[string]struct {
		while   func(w world)
		want    string
		written []string
	}{
		"all as shown": {while: func(world) {}, want: "3 of 3", written: three},
		"one changed": {
			while:   func(w world) { w.audio(t, "Ann/B/2.flac", model.Tags{"ALBUM": {"Ann/B"}, "ALBUMARTIST": {"Ann"}}) },
			want:    "2 of 3, Ann/B changed",
			written: []string{"Ann/A", "Ann/C"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := threeAlbums(t)
			run := w.askUnbegun(t)
			one.while(w)
			w.scanAll(t)
			before := w.musicTree(t)

			again := w.started(t)
			restored(t, again.runs)
			drain(t, again.runs)
			if got := told(again.library.Many()); got != one.want || again.library.Many().Run != run {
				t.Error(got, again.library.Many().Run)
			}
			w.writtenOnce(t, run, one.written...)
			w.allBack(t, run, before)
		})
	}
}

// askUnbegun asks for the MOOD while the queue of runs is busy, then ends the
// program before the run begins.
func (w world) askUnbegun(t *testing.T) (run int64) {
	t.Helper()
	queue := w.runs(t)
	cut, over := cuttable(t, queue)
	preview := w.wishMood(t)
	began := make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-began
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	run = w.library.Many().Run
	cut()
	over()
	return run
}

// scanAll reads the library, whatever became of it.
func (w world) scanAll(t *testing.T) {
	t.Helper()
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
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

func (w *world) useWriter(writer change.Writer) {
	w.changes = change.New(repos.NewChanges(w.db), repos.NewMark(w.db), writer, w.folders)
}

// The program dies at any step of a change, of the first album or a later one:
// after the repair the run goes on under its number, writes no album twice and
// is one to take back.
func TestRunCrashInAChange(t *testing.T) {
	const steps = 4 // two of each of the first two albums
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range steps {
			t.Run(fmt.Sprint(how, " at ", at), func(t *testing.T) {
				w, before := threeAlbums(t)
				died := make(chan struct{})
				failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
				w.useWriter(exiting{failing, died})
				w.library.UseChanges(w.changes, served(t))
				queue := w.runs(t)
				servedToDeath(t, queue)
				run := w.askMood(t)
				select {
				case <-died:
				case <-time.After(editWait):
					t.Fatal("no such step")
				}

				w.useWriter(apply.New(w.folders, apply.Writable))
				if err := w.changes.Repair(); err != nil {
					t.Fatal(err)
				}
				again := w.started(t)
				restored(t, again.runs)
				drain(t, again.runs)
				if got := told(again.library.Many()); got != "3 of 3" || again.library.Many().Run != run {
					t.Error(got, again.library.Many().Run)
				}
				w.writtenOnce(t, run, three...)
				w.allBack(t, run, before)
			})
		}
	}
}

// unmount takes the mark of the library away, as an empty mount point has none.
func (w world) unmount(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], scan.MarkName)); err != nil {
		t.Error(err)
	}
}

// The library goes away, or turns read-only, under the second change: the run
// ends there and no album is blamed. Seen before the next change, none is left
// behind; told by the change itself, that one stays planned.
func TestRunUnwritable(t *testing.T) {
	for name, one := range map[string]struct {
		at     int
		act    func(t *testing.T, w world) error
		stored int // changes stored beside the first
	}{
		// Seen before the next change is stored.
		"not mounted": {at: 1, act: func(t *testing.T, w world) error { w.unmount(t); return nil }},
		// Told by the change itself, which is stored then.
		"read-only": {at: 2, act: func(*testing.T, world) error { return apply.ErrReadOnly }, stored: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := threeAlbums(t)
			queue := w.runs(t)
			cuttable(t, queue)
			w.atChange(one.at, func() error { return one.act(t, w) })
			w.askMood(t)
			if got := ran(t, w.library, queue); got != "1 of 3, stopped, ended" {
				t.Error(got)
			}
			if moody := w.moody(t, three); !slices.Equal(moody, three[:1]) {
				t.Errorf("written: %v", moody)
			}
			if n := w.count(t, "changes"); n != 1+one.stored {
				t.Errorf("%d changes stored", n)
			}
			if n := w.count(t, "jobs"); n != 0 {
				t.Errorf("%d jobs left", n)
			}
		})
	}
}

// A run that comes back to a library that cannot be written ends at once and is
// forgotten.
func TestRunBackUnwritable(t *testing.T) {
	for name, one := range map[string]func(t *testing.T, w *world){
		"not mounted": func(t *testing.T, w *world) { w.unmount(t) },
		"read-only":   func(_ *testing.T, w *world) { w.useWriter(apply.New(w.folders, apply.ReadOnly)) },
	} {
		t.Run(name, func(t *testing.T) {
			w, before := threeAlbums(t)
			w.askUnbegun(t)
			one(t, &w)

			again := w.started(t)
			restored(t, again.runs)
			drain(t, again.runs)
			if got := told(again.library.Many()); got != "0 of 3, stopped, ended" {
				t.Error(got)
			}
			after := w.musicTree(t)
			delete(before, filepath.Join(w.folders[model.RootLibrary], scan.MarkName))
			delete(after, filepath.Join(w.folders[model.RootLibrary], scan.MarkName))
			if !maps.Equal(after, before) || w.count(t, "changes") != 0 || w.count(t, "jobs") != 0 {
				t.Errorf("%d changes, %d jobs, %v", w.count(t, "changes"), w.count(t, "jobs"), after)
			}
		})
	}
}

// What another service does to the albums of a run is not done again after a
// restart, also when its change was taken back.
func TestRunTasksOutliveRestart(t *testing.T) {
	for name, state := range map[string]model.ChangeState{"as it is": model.StateApplied, "taken back": model.StateUndone} {
		t.Run(name, func(t *testing.T) {
			w := editable(t)
			log := repos.NewChanges(w.db)
			var did []string
			// stores notes what was done, as the change of a task does.
			stores := func(then func()) func(string, []byte) func(int64) error {
				return func(folder string, _ []byte) func(int64) error {
					return func(run int64) error {
						did = append(did, folder)
						_, err := log.Add(model.Change{Kind: model.ChangeEdit, Folder: folder, State: state, Run: run})
						then()
						return err
					}
				}
			}

			queue := w.runs(t)
			cut, over := cuttable(t, queue)
			w.library.UseTasks(albumcare.ForTags, stores(cut))
			tasks := []albumcare.Task{{Folder: "Ann/A", Data: []byte("a")}, {Folder: "Ann/B", Data: []byte("b")}}
			if err := w.library.AskTasks(albumcare.ForTags, tasks); err != nil {
				t.Fatal(err)
			}
			run := w.library.Many().Run
			over()

			again := w.started(t)
			again.library.UseTasks(albumcare.ForTags, stores(func() {}))
			restored(t, again.runs)
			drain(t, again.runs)
			if got := told(again.library.Many()); got != "2 of 2" || again.library.Many().Run != run {
				t.Error(got, again.library.Many().Run)
			}
			if !slices.Equal(did, []string{"Ann/A", "Ann/B"}) {
				t.Error("done:", did)
			}
		})
	}
}
