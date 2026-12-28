package change_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// notUTF8 is a name in Latin-1, "Nébel".
const notUTF8 = "N\xe9bel.mp3"

// original are the files of the entry "Fog" of backup.
var original = []string{"CD1/01.mp3", "CD2/01.mp3", "CD2/Scans/back.PNG", ".hidden", "Bonus/.more/map.pdf", "cover.jpg", notUTF8}

var originalTime = time.Date(2003, 4, 5, 6, 7, 8, 9000, time.UTC)

// newBackup is a library of books with originals in backup.
func newBackup(t *testing.T) world {
	t.Helper()
	w := newShelf(t)
	w.folders[model.RootBackup] = t.TempDir()
	for _, name := range original {
		w.keep(t, "Fog/"+name, name)
	}
	w.keep(t, "Sea/01.mp3", "another book")
	w.keep(t, "Rain.mp3", "a loose file")
	return w
}

// keep writes a file of backup, with time and rights of its own.
func (w world) keep(t *testing.T, rel, content string) {
	t.Helper()
	abs := filepath.Join(w.folders[model.RootBackup], rel)
	if err := errors.Join(os.MkdirAll(filepath.Dir(abs), 0o755), os.WriteFile(abs, []byte(content), 0o644),
		os.Chmod(abs, 0o640), os.Chtimes(abs, originalTime, originalTime)); err != nil {
		t.Fatal(err)
	}
}

// lastingMark is the file backup keeps from the first retirement on.
const lastingMark = model.OwnPrefix + "backup"

// originals is the tree of backup, its files with time and rights, without the
// lasting mark.
func (w world) originals(t *testing.T) map[string]string {
	t.Helper()
	dir := w.folders[model.RootBackup]
	out := map[string]string{}
	for path, sum := range testkit.Tree(t, dir) {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() {
			sum += fmt.Sprint(info.ModTime().UTC(), info.Mode())
		}
		out[strings.TrimPrefix(path, dir)] = sum
	}
	delete(out, "/"+lastingMark)
	return out
}

// retiring is the change that puts the entry in the trash, not stored.
func (w world) retiring(t *testing.T, entry string) model.Change {
	t.Helper()
	info, err := os.Stat(filepath.Join(w.folders[model.RootBackup], entry))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{""}
	if info.IsDir() {
		if names, err = scan.Every(w.folders, model.Place{Root: model.RootBackup, Rel: entry}); err != nil {
			t.Fatal(err)
		}
	}
	var held []plan.Held
	for _, name := range names {
		held = append(held, plan.Held{Name: name, Sum: w.sum(t, model.Place{Root: model.RootBackup, Rel: filepath.Join(entry, name)})})
	}
	planned, err := plan.Retire(entry, held, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

func (w world) retirement(t *testing.T, entry string) model.Change {
	t.Helper()
	planned, err := w.good().Preview(w.retiring(t, entry), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// retiredFiles counts the files a change has put in the trash.
func (w world) retiredFiles(t *testing.T, planned model.Change) (n int) {
	t.Helper()
	for _, step := range planned.Steps {
		if sum, err := scan.SumAt(w.folders, step.To); err == nil && sum == step.FromSum {
			n++
		}
	}
	return n
}

func TestRetireAndUndo(t *testing.T) {
	for entry, left := range map[string][]string{
		"Fog":      {"", "/Rain.mp3", "/Sea", "/Sea/01.mp3"},
		"Sea":      nil,
		"Rain.mp3": nil,
	} {
		w := newBackup(t)
		before, library := w.originals(t), w.library(t)
		planned := w.retirement(t, entry)
		if got := w.originals(t); !maps.Equal(got, before) {
			t.Fatalf("%s: the preview changed backup: %v", entry, got)
		}
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", entry, err)
		}
		if n := w.retiredFiles(t, planned); n != len(planned.Steps) {
			t.Errorf("%s: %d of %d in the trash", entry, n, len(planned.Steps))
		}
		got := slices.Sorted(maps.Keys(w.originals(t)))
		if left != nil && !slices.Equal(got, left) || slices.Contains(got, "/"+entry) {
			t.Errorf("%s: left in backup: %q", entry, got)
		}

		done, err := w.good().Get(planned.ID)
		if err != nil {
			t.Fatal(err)
		}
		if name, _ := change.NameOf(done); name != entry || change.DeedOf(done) != change.DeedTrash || done.Library != booksName {
			t.Errorf("%s: told as %q, %s, %q", entry, name, change.DeedOf(done), done.Library)
		}

		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Fatalf("%s: undo: %v", entry, err)
		}
		if got := w.originals(t); !maps.Equal(got, before) {
			t.Errorf("%s: after undo:\n%v\nwant\n%v", entry, got, before)
		}
		if got := w.library(t); !maps.Equal(got, library) {
			t.Errorf("%s: library: %v", entry, got)
		}
	}
}

// Backup stays when its last entry left, with its mark alone.
func TestRetireLast(t *testing.T) {
	w := newBackup(t)
	for _, entry := range []string{"Fog", "Sea", "Rain.mp3"} {
		if err := w.good().Apply(w.retirement(t, entry).ID); err != nil {
			t.Fatalf("%s: %v", entry, err)
		}
	}
	left, err := os.ReadDir(w.folders[model.RootBackup])
	if err != nil || len(left) != 1 || left[0].Name() != lastingMark {
		t.Errorf("%v %v", left, err)
	}
}

// Two of one second do not meet in the trash.
func TestRetireAgainSameSecond(t *testing.T) {
	w := newBackup(t)
	first := w.retirement(t, "Rain.mp3")
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	w.keep(t, "Rain.mp3", "another")
	second := w.retirement(t, "Rain.mp3")
	if second.Steps[0].To == first.Steps[0].To {
		t.Fatalf("one place: %v", second.Steps[0].To)
	}
	if err := w.good().Apply(second.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRetireReadOnly(t *testing.T) {
	w := newBackup(t)
	before := w.originals(t)
	readOnly := w.service(apply.New(w.folders, apply.ReadOnly))
	planned, err := readOnly.Preview(w.retiring(t, "Fog"), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := readOnly.Apply(planned.ID); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("apply: %v", err)
	}
	if got := w.originals(t); !maps.Equal(got, before) {
		t.Errorf("changed: %v", got)
	}

	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	gone := w.originals(t)
	if _, err := readOnly.Undo(planned.ID); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("undo: %v", err)
	}
	if got := w.originals(t); !maps.Equal(got, gone) {
		t.Errorf("changed: %v", got)
	}
}

// Without the mark of its library nothing is retired: the disk may be away.
func TestRetireNeedsMark(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	before := w.originals(t)
	if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], scan.MarkName)); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrLibrary) {
		t.Errorf("apply: %v", err)
	}
	if got := w.originals(t); !maps.Equal(got, before) {
		t.Errorf("changed: %v", got)
	}
}

// What is not as the preview saw it stays, all of it.
func TestRetireRefusesChanged(t *testing.T) {
	for name, edit := range map[string]func(t *testing.T, w world, dir string) error{
		"changed": func(t *testing.T, w world, _ string) error { w.keep(t, "Fog/cover.jpg", "new"); return nil },
		"added":   func(t *testing.T, w world, _ string) error { w.keep(t, "Fog/CD1/02.mp3", "new"); return nil },
		"hidden":  func(t *testing.T, w world, _ string) error { w.keep(t, "Fog/.new", "new"); return nil },
		"half":    func(t *testing.T, w world, _ string) error { w.keep(t, "Fog/.kontor-new", "new"); return nil },
		"gone":    func(_ *testing.T, _ world, dir string) error { return os.Remove(filepath.Join(dir, "Fog/cover.jpg")) },
		"all gone": func(_ *testing.T, _ world, dir string) error {
			return os.RemoveAll(filepath.Join(dir, "Fog"))
		},
	} {
		w := newBackup(t)
		planned := w.retirement(t, "Fog")
		if err := edit(t, w, w.folders[model.RootBackup]); err != nil {
			t.Fatal(err)
		}
		before := w.originals(t)
		if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.originals(t); !maps.Equal(got, before) || w.retiredFiles(t, planned) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A link in the entry, or the entry as a link, is refused.
func TestRetireRefusesLinks(t *testing.T) {
	for name, c := range map[string]struct{ link, target string }{
		"to a file":         {"Fog/link", "cover.jpg"},
		"to a folder":       {"Fog/link", "../Sea"},
		"out of backup":     {"Fog/link", "../../"},
		"leads nowhere":     {"Fog/link", "none"},
		"the entry":         {"Link", "Sea"},
		"the entry, a file": {"Link", "Rain.mp3"},
	} {
		w := newBackup(t)
		if err := os.Symlink(c.target, filepath.Join(w.folders[model.RootBackup], c.link)); err != nil {
			t.Fatal(err)
		}
		entry, _, _ := strings.Cut(c.link, "/")
		linked, err := plan.Retire(entry, []plan.Held{{Name: strings.TrimPrefix(strings.TrimPrefix(c.link, entry), "/"), Sum: "x"}}, replaceTime)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.good().Preview(linked, model.OriginOwner); !errors.Is(err, scan.ErrOdd) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The folder became a link to one with the same files after the preview.
	w := newBackup(t)
	planned := w.retirement(t, "Sea")
	dir := w.folders[model.RootBackup]
	if err := errors.Join(os.Rename(filepath.Join(dir, "Sea"), filepath.Join(dir, "Other")), os.Symlink("Other", filepath.Join(dir, "Sea"))); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, scan.ErrOdd) {
		t.Errorf("apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Other/01.mp3")); err != nil {
		t.Error(err)
	}
}

func TestRetireOutside(t *testing.T) {
	w := newBackup(t)
	planned := w.retiring(t, "Sea")
	planned.Steps[0].To.Rel = "../x"
	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, files.ErrOutside) {
		t.Errorf("%v", err)
	}
}

// Without the setting there is no backup, and the music has none at all.
func TestRetireWithoutBackup(t *testing.T) {
	w := newBackup(t)
	planned := w.retiring(t, "Fog")
	music := newWorld(t)
	if _, err := music.good().Preview(planned, model.OriginOwner); !errors.Is(err, files.ErrOutside) {
		t.Errorf("music: %v", err)
	}
	delete(w.folders, model.RootBackup)
	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, files.ErrOutside) {
		t.Errorf("books: %v", err)
	}
}

// Undo takes no place that is taken: of a file, or of the entry as a whole.
func TestRetireUndoRefusesTaken(t *testing.T) {
	for name, c := range map[string]struct{ entry, rel string }{
		"the same file":  {"Fog", "Fog/cover.jpg"},
		"another file":   {"Fog", "Fog/new.mp3"},
		"the loose file": {"Rain.mp3", "Rain.mp3"},
	} {
		w := newBackup(t)
		planned := w.retirement(t, c.entry)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		w.keep(t, c.rel, "came since")
		before := w.originals(t)
		if _, err := w.good().Undo(planned.ID); !errors.Is(err, change.ErrOccupied) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.originals(t); !maps.Equal(got, before) || w.retiredFiles(t, planned) != len(planned.Steps) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A crash or an error at any step leaves the entry whole on one side.
func TestRetireCrashAtEveryStep(t *testing.T) {
	steps := len(original)
	for _, how := range []testkit.FailHow{testkit.FailError, testkit.FailCrashBefore, testkit.FailCrashAfter} {
		for at := range steps {
			w := newBackup(t)
			before, what := w.originals(t), fmt.Sprintf("%d at %d", how, at)
			planned := w.retirement(t, "Fog")
			run := func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) }
			if how == testkit.FailError {
				run()
				if state := w.state(t, planned.ID); state != model.StateFailed {
					t.Errorf("%s: state %s", what, state)
				}
			} else {
				crash(t, run)
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if n := w.retiredFiles(t, planned); n != steps {
					t.Errorf("%s: %d in the trash", what, n)
				}
				if _, err := w.good().Undo(planned.ID); err != nil {
					t.Fatalf("%s: undo: %v", what, err)
				}
			}
			if got := w.originals(t); !maps.Equal(got, before) {
				t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
			}
		}
	}
}

func TestRetireUndoCrashAtEveryStep(t *testing.T) {
	steps := len(original)
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashAfter} {
		for at := range steps {
			w := newBackup(t)
			before, what := w.originals(t), fmt.Sprintf("%d at %d", how, at)
			planned := w.retirement(t, "Fog")
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			crash(t, func() { _, _ = w.service(w.failing(at, how, nil)).Undo(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			if state := w.state(t, planned.ID); state != model.StateUndone {
				t.Errorf("%s: state %s", what, state)
			}
			if got := w.originals(t); !maps.Equal(got, before) {
				t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
			}
		}
	}
}

// An entry is not the folder of the same name in a library: neither holds up
// or outdates the other.
func TestRetireApartFromBooks(t *testing.T) {
	w := newBackup(t)
	book := w.plannedBook(t, readyBook)
	if err := w.good().Apply(book.ID); err != nil {
		t.Fatal(err)
	}
	w.keep(t, "Ann Lee"+"/1.mp3", "original")
	planned := w.retirement(t, "Ann Lee")
	crash(t, func() { _ = w.service(w.failing(0, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	if err := w.good().Repair(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(book.ID); err != nil {
		t.Errorf("undo the book: %v", err)
	}
}

// A backup that is not there fails what is asked of it, and nothing else.
func TestRetireBackupAway(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Sea")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(w.folders[model.RootBackup]); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("undo: %v", err)
	}
	if w.retiredFiles(t, planned) != 1 {
		t.Error("the original left the trash")
	}
	if err := w.good().Apply(w.plannedBook(t, readyBook).ID); err != nil {
		t.Errorf("a book: %v", err)
	}
}

// A backup that goes while an original comes back says nothing of the library.
func TestRetireBackupGoesMidway(t *testing.T) {
	w := newBackup(t)
	planned := w.retirement(t, "Fog")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	backup := w.folders[model.RootBackup]
	away := func() {
		if err := errors.Join(os.Rename(backup, backup+".away"), os.Mkdir(backup, 0o755)); err != nil {
			t.Error(err)
		}
	}
	s := w.service(&addingWriter{Writer: w.writer(), add: away})
	if _, err := s.Undo(planned.ID); !change.Unwritable(err) {
		t.Fatalf("undo: %v", err)
	}
	if got := s.Known(); !got.Asked || got.Err != nil {
		t.Errorf("of the library: %+v", got)
	}
}

// A file that comes while the entry is moved does not stay behind alone: all of
// it stays.
func TestRetireFileCameMeanwhile(t *testing.T) {
	for _, name := range []string{"Fog/CD1/02.mp3", "Fog/.kontor-new"} {
		for at := range original {
			w := newBackup(t)
			planned := w.retirement(t, "Fog")
			adding := &addingWriter{Writer: w.writer(), after: at, add: func() { w.keep(t, name, "came meanwhile") }}
			if err := w.service(adding).Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
				t.Errorf("%s after %d: %v", name, at, err)
			}
			if state := w.state(t, planned.ID); state != model.StateFailed || w.retiredFiles(t, planned) != 0 {
				t.Errorf("%s after %d: %s, %d in the trash", name, at, state, w.retiredFiles(t, planned))
			}
			for _, step := range planned.Steps {
				if w.sum(t, step.From) != step.FromSum {
					t.Errorf("%s after %d: %s is not back", name, at, step.From)
				}
			}
		}
	}
}
