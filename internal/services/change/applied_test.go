package change_test

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// told collects what a service reports as altered.
type told [][]string

// listening is a service that writes with writer and notes what it reports.
func (w world) listening(writer change.Writer) (*told, *change.Service) {
	got := &told{}
	service := w.service(writer)
	service.OnApplied(func(folders []string) { *got = append(*got, folders) })
	return got, service
}

func (got *told) want(t *testing.T, what string, want ...[]string) {
	t.Helper()
	if !reflect.DeepEqual([][]string(*got), want) && (len(*got) > 0 || len(want) > 0) {
		t.Errorf("%s: told %v, want %v", what, *got, want)
	}
	*got = nil
}

func TestToldImportAndUndo(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	got, service := w.listening(w.writer())
	got.want(t, "preview")

	if err := service.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	got.want(t, "import", []string{planned.Folder})

	if _, err := service.Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	got.want(t, "undo", []string{planned.Folder})
}

func TestToldReplace(t *testing.T) {
	w := newWorld(t)
	w.oldAlbum(t)
	planned := w.plannedReplace(t, newFolder)
	got, service := w.listening(w.writer())

	if err := service.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	got.want(t, "replace", []string{newFolder, oldFolder})
}

// A change that was taken back is told: a scan may have read it half-done.
func TestToldTakenBack(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	got, service := w.listening(w.failing(1, testkit.FailError, nil))
	if err := service.Apply(planned.ID); err == nil {
		t.Fatal("no failure")
	}
	got.want(t, "failed import", []string{planned.Folder})
}

// A change of the inbox alone alters no library.
func TestNotTold(t *testing.T) {
	w := newWorld(t)
	w.shelf(t)
	shelve := w.plannedShelve(t, targets()["lane"])
	got, service := w.listening(w.writer())
	if err := service.Apply(shelve.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Undo(shelve.ID); err != nil {
		t.Fatal(err)
	}
	got.want(t, "shelve and undo")
}

// What a crash interrupted is told once the start finishes it.
func TestToldAfterCrash(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	crash(t, func() { _ = w.service(w.failing(1, testkit.FailCrashBefore, nil)).Apply(planned.ID) })

	got, service := w.listening(w.writer())
	if err := service.Repair(); err != nil {
		t.Fatal(err)
	}
	got.want(t, "repair", []string{planned.Folder})
}

func TestToldRetry(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	crash(t, func() { _ = w.service(w.failing(2, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	odd := w.path(planned.Steps[0].To)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})

	got, service := w.listening(w.writer())
	if err := service.Repair(); err == nil {
		t.Fatal("not stuck")
	}
	got.want(t, "stuck")

	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	if err := service.Retry(planned.ID); err != nil {
		t.Fatal(err)
	}
	got.want(t, "retry", []string{planned.Folder})
}

func (w world) writer() change.Writer { return apply.New(w.folders, apply.Writable) }

// A guard is asked before a change is carried out, and not when it is taken back:
// what is done can always be undone.
func TestGuard(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	service, no := w.service(w.writer()), errors.New("no")
	service.Guard(func(model.Change) error { return no })
	if err := service.Apply(planned.ID); !errors.Is(err, no) {
		t.Fatalf("not asked: %v", err)
	}

	service.Guard(func(model.Change) error { return nil })
	if err := service.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	service.Guard(func(model.Change) error { return no })
	if _, err := service.Undo(planned.ID); err != nil {
		t.Errorf("undo: %v", err)
	}
}
