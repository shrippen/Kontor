package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const moveFrom, moveTo = "Ann/[Fog]", "Ann/Rain/1 - Fog"

// moves are the ways a book lies in its library, and where it goes.
var moves = map[string]struct {
	from, to string
	m4b      string // gets the name "Fog.m4b"
	files    []string
}{
	"m4b":           {moveFrom, moveTo, "x.m4b", []string{"x.m4b", "desc.txt", "cover.jpg", ".hidden", "Extras/.more/map.pdf"}},
	"discs":         {moveFrom, moveTo, "", []string{"CD1/1.mp3", "CD2/1.mp3", "CD2/2.mp3", "reader.txt"}},
	"up one folder": {"Ann/Fog/x/y", "Ann/Fog", "a.m4b", []string{"a.m4b", "z/desc.txt"}},
}

// relocated lays the files of a book into the library and plans its move; not
// stored.
func (w world) relocated(t *testing.T, how string) model.Change {
	t.Helper()
	c := moves[how]
	book := plan.Relocation{Title: "Fog", From: c.from, To: c.to, M4B: c.m4b, Name: "Fog.m4b"}
	for i, name := range c.files {
		place := model.Place{Root: model.RootLibrary, Rel: c.from + "/" + name}
		w.put(t, place.Rel, "text of "+name)
		if err := errors.Join(os.Chmod(w.path(place), 0o600+os.FileMode(i)), os.Chtimes(w.path(place), replaceTime, replaceTime)); err != nil {
			t.Fatal(err)
		}
		book.Held = append(book.Held, plan.Held{Name: name, Sum: w.sum(t, place)})
	}
	planned, err := plan.Move(book)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// put writes a file of the library.
func (w world) put(t *testing.T, rel, text string) {
	t.Helper()
	abs := w.path(model.Place{Root: model.RootLibrary, Rel: rel})
	if err := errors.Join(os.MkdirAll(filepath.Dir(abs), 0o755), os.WriteFile(abs, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
}

// moving is relocated beside another book, stored.
func (w world) moving(t *testing.T, how string) model.Change {
	t.Helper()
	w.put(t, "Ann/Sea/Sea.m4b", "another")
	planned, err := w.good().Preview(w.relocated(t, how), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// exact is the tree of the library with times and rights of the files, and
// that of the trash.
func (w world) exact(t *testing.T) map[string]string {
	t.Helper()
	out := w.library(t)
	for name, sum := range out {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() {
			out[name] = fmt.Sprint(sum, info.ModTime().UTC(), info.Mode())
		}
	}
	for name, sum := range w.trash(t) {
		out[filepath.Join(w.folders[model.RootTrash], name)] = sum
	}
	return out
}

// checkMoved makes sure each file of before is where the change says, as it
// was, and no folder is left empty.
func (w world) checkMoved(t *testing.T, what string, planned model.Change, before map[string]string) {
	t.Helper()
	got, files := w.exact(t), 0
	for _, sum := range before {
		if sum != "folder" {
			files++
		}
	}
	for _, step := range planned.Steps {
		if sum := got[w.path(step.To)]; sum == "" || sum != before[w.path(step.From)] {
			t.Errorf("%s: %s is %q, was %q", what, step.To, sum, before[w.path(step.From)])
		}
	}
	for path, sum := range got {
		if sum != "folder" {
			files--
		} else if entries, err := os.ReadDir(path); err != nil || (len(entries) == 0 && path != w.folders[model.RootTrash]) {
			t.Errorf("%s: %s is empty, %v", what, path, err)
		}
	}
	if files != 0 {
		t.Errorf("%s: %d files are gone", what, files)
	}
}

// A book goes with all its files, and undo gives back the same tree.
func TestMoveAndUndo(t *testing.T) {
	for how := range moves {
		w := newShelf(t)
		planned := w.moving(t, how)
		before := w.exact(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		w.checkMoved(t, how, planned, before)

		undone, err := w.good().Undo(planned.ID)
		if err != nil {
			t.Fatalf("%s: undo: %v", how, err)
		}
		if got := w.exact(t); !maps.Equal(got, before) {
			t.Errorf("%s: after undo:\n%v\nwant\n%v", how, got, before)
		}
		if w.state(t, planned.ID) != model.StateUndone || w.state(t, undone.ID) != model.StateApplied {
			t.Errorf("%s: %s, %s", how, w.state(t, planned.ID), w.state(t, undone.ID))
		}
	}
}

// An error at any step leaves all as before.
func TestMoveFails(t *testing.T) {
	for how, c := range moves {
		for at := range c.files {
			what := fmt.Sprintf("%s at %d", how, at)
			w := newShelf(t)
			planned := w.moving(t, how)
			before := w.exact(t)
			if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s: %v", what, err)
			}
			if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateFailed {
				t.Errorf("%s: %s %v", what, w.state(t, planned.ID), got)
			}

			// The undo keeps the book in its new folder then.
			w = newShelf(t)
			planned = w.moving(t, how)
			before = w.exact(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := w.service(w.failing(at, testkit.FailError, nil)).Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s: undo: %v", what, err)
			}
			w.checkMoved(t, what, planned, before)
		}
	}
}

// A crash at any step of it or of its undo is repaired.
func TestMoveCrash(t *testing.T) {
	for how, c := range moves {
		for _, dies := range crashes {
			for at := range c.files {
				what := fmt.Sprintf("%s, how %d at %d", how, dies, at)
				w := newShelf(t)
				planned := w.moving(t, how)
				before := w.exact(t)

				crash(t, func() { _ = w.service(w.failing(at, dies, nil)).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				w.checkMoved(t, what, planned, before)

				crash(t, func() { _, _ = w.service(w.failing(at, dies, nil)).Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: undo: %v", what, err)
				}
				if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateUndone {
					t.Errorf("%s: after undo: %s %v", what, w.state(t, planned.ID), got)
				}
			}
		}
	}
}

// A crash while a failed move is taken back is repaired too.
func TestMoveCrashTakingBack(t *testing.T) {
	for _, dies := range crashes {
		w := newShelf(t)
		planned := w.moving(t, "m4b")
		before := w.exact(t)
		then := &testkit.Failing{At: 4, How: dies}
		crash(t, func() { _ = w.service(w.failing(3, testkit.FailError, then)).Apply(planned.ID) })
		if err := w.good().Repair(); err != nil {
			t.Fatal(err)
		}
		if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("how %d: %s %v", dies, w.state(t, planned.ID), got)
		}
	}
}

// inTheWay are what may come between the preview and the move, below the
// library, and what is said of it.
var inTheWay = map[string]struct {
	do   func(w world, lib string) error
	want error
}{
	"new file":         {func(_ world, lib string) error { return write(lib, moveFrom+"/new.txt") }, change.ErrChanged},
	"new hidden file":  {func(_ world, lib string) error { return write(lib, moveFrom+"/.a/.b") }, change.ErrChanged},
	"half written":     {func(_ world, lib string) error { return write(lib, moveFrom+"/.kontor-x.m4b") }, change.ErrChanged},
	"new link":         {func(_ world, lib string) error { return os.Symlink("x.m4b", filepath.Join(lib, moveFrom, "l.m4b")) }, change.ErrChanged},
	"file gone":        {func(_ world, lib string) error { return os.Remove(filepath.Join(lib, moveFrom, "desc.txt")) }, change.ErrChanged},
	"file changed":     {func(_ world, lib string) error { return write(lib, moveFrom+"/desc.txt") }, change.ErrChanged},
	"folder gone":      {func(_ world, lib string) error { return os.RemoveAll(filepath.Join(lib, moveFrom)) }, change.ErrChanged},
	"target taken":     {func(_ world, lib string) error { return write(lib, moveTo+"/CD1/1.mp3") }, change.ErrOccupied},
	"target half":      {func(_ world, lib string) error { return write(lib, moveTo+"/.kontor-x.m4b") }, change.ErrOccupied},
	"target is a file": {func(_ world, lib string) error { return write(lib, moveTo) }, change.ErrOccupied},
	"one folder": {func(_ world, lib string) error {
		return errors.Join(os.Mkdir(filepath.Join(lib, "Ann/Rain"), 0o755), os.Symlink("../[Fog]", filepath.Join(lib, moveTo)))
	}, change.ErrOneFolder},
	"one folder above": {func(_ world, lib string) error { return os.Symlink("[Fog]", filepath.Join(lib, "Ann/Rain")) }, change.ErrOneFolder},
}

func write(lib, rel string) error {
	abs := filepath.Join(lib, rel)
	return errors.Join(os.MkdirAll(filepath.Dir(abs), 0o755), os.WriteFile(abs, []byte("other"), 0o644))
}

// What the preview did not see stops the move before its first step.
func TestMoveRefuses(t *testing.T) {
	for name, c := range inTheWay {
		w := newShelf(t)
		planned := w.moving(t, "m4b")
		if err := c.do(w, w.folders[model.RootLibrary]); err != nil {
			t.Fatal(name, err)
		}
		before, err := scan.Names(w.folders, model.Place{Root: model.RootLibrary, Rel: "."})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.good().Apply(planned.ID); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, c.want) {
			t.Errorf("%s: preview: %v, want %v", name, err, c.want)
		}
		after, err := scan.Names(w.folders, model.Place{Root: model.RootLibrary, Rel: "."})
		if err != nil || fmt.Sprint(after) != fmt.Sprint(before) || w.state(t, planned.ID) != model.StatePlanned {
			t.Errorf("%s: %s %v %v", name, w.state(t, planned.ID), after, err)
		}
	}
}

// Folders without a file are no obstacle where the book goes, there or back.
func TestMoveIntoEmpty(t *testing.T) {
	w := newShelf(t)
	planned := w.moving(t, "m4b")
	before := w.exact(t)
	for _, folder := range []string{moveTo + "/Extras", moveTo + "/CD9/x"} {
		if err := os.MkdirAll(filepath.Join(w.folders[model.RootLibrary], folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{moveTo + "/CD9/x", moveTo + "/CD9"} { // nobody but the owner knows what for
		if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], folder)); err != nil {
			t.Error(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(w.folders[model.RootLibrary], moveFrom), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.exact(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// The undo is refused, before its first step, when the old folder has a book
// again, something came to the new one, or a later change wrote there.
func TestMoveUndoRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		want error
	}{
		"old folder taken": {moveFrom + "/other.m4b", change.ErrOccupied},
		"a file came":      {moveTo + "/new.txt", change.ErrChanged},
		"a hidden one":     {moveTo + "/.x/y", change.ErrChanged},
		"a file changed":   {moveTo + "/desc.txt", change.ErrChanged},
	} {
		w := newShelf(t)
		planned := w.moving(t, "m4b")
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		w.put(t, c.file, "other")
		before := w.exact(t)
		if _, err := w.good().Undo(planned.ID); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateApplied {
			t.Errorf("%s: %s %v", name, w.state(t, planned.ID), got)
		}
	}
}

// Changes of a book are undone in the reverse order, whichever of its folders
// they name.
func TestMoveOrder(t *testing.T) {
	w := newShelf(t)
	w.relocated(t, "m4b")
	rewrite := func(folder string) model.Change {
		file := folder + "/desc.txt"
		sum := w.sum(t, model.Place{Root: model.RootLibrary, Rel: file})
		planned, err := w.good().Preview(plan.Rewrite("Fog", file, sum, "new in "+folder, replaceTime), model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		return planned
	}
	apply := func(planned model.Change) {
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
	}
	first := rewrite(moveFrom)
	apply(first)
	w.moved(t, moveFrom, moveTo)
	move, err := w.good().Get(first.ID + 1)
	if err != nil {
		t.Fatal(err)
	}
	last := rewrite(moveTo)
	apply(last)
	for _, early := range []model.Change{first, move} {
		if _, err := w.good().Undo(early.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("%s before a later one: %v", early.Kind, err)
		}
	}
	for _, next := range []model.Change{last, move, first} {
		if _, err := w.good().Undo(next.ID); err != nil {
			t.Errorf("%s: %v", next.Kind, err)
		}
	}
}

// moved plans the move of a folder of the library as it is, and carries it out.
func (w world) moved(t *testing.T, from, to string) {
	t.Helper()
	held, err := scan.Every(w.folders, model.Place{Root: model.RootLibrary, Rel: from})
	if err != nil {
		t.Fatal(err)
	}
	book := plan.Relocation{Title: "Fog", From: from, To: to}
	for _, name := range held {
		book.Held = append(book.Held, plan.Held{Name: name, Sum: w.sum(t, model.Place{Root: model.RootLibrary, Rel: from + "/" + name})})
	}
	planned, err := plan.Move(book)
	if err != nil {
		t.Fatal(err)
	}
	if planned, err = w.good().Preview(planned, model.OriginOwner); err == nil {
		err = w.good().Apply(planned.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A book that was moved, even twice, is still in the library: a preview from
// before its import does not take it in once more. Once the owner removed it,
// that is free again.
func TestMovedBookOnce(t *testing.T) {
	w := newShelf(t)
	old := w.plannedBook(t, joinedBook)
	// Kontor's own try: a newer preview of the owner would take the place of old.
	first, err := w.good().Preview(w.bookOf(t, joinedBook), model.OriginAuto)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}
	w.moved(t, bookFolder, "Ann Lee/Fog")
	w.moved(t, "Ann Lee/Fog", "Ann Lee/1 - Fog")

	w.bookOf(t, joinedBook) // copied back into the inbox
	if err := os.Rename(filepath.Join(w.folders[model.RootTrash], path.Dir(plan.InTrash("x", replaceTime).Rel)), filepath.Join(w.folders[model.RootTrash], "away")); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(old.ID); !errors.Is(err, change.ErrImported) || !strings.Contains(err.Error(), "Ann Lee/1 - Fog") {
		t.Errorf("a second time: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(w.folders[model.RootLibrary], "Ann Lee")); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(old.ID); err != nil {
		t.Errorf("after it was removed: %v", err)
	}
}

// addingWriter has another program put a file into the library after a step.
type addingWriter struct {
	change.Writer
	after int
	add   func()
	count int
}

func (a *addingWriter) Do(step model.Step) error {
	err := a.Writer.Do(step)
	if a.count == a.after {
		a.add()
	}
	a.count++
	return err
}

// A file that comes to the old folder while the book moves would stay alone:
// the book goes back to it, there and at the undo.
func TestMoveFileCame(t *testing.T) {
	for at := range moves["m4b"].files {
		w := newShelf(t)
		planned := w.moving(t, "m4b")
		came := func(folder string) change.Writer {
			return &addingWriter{Writer: w.writer(), after: at, add: func() { w.put(t, folder+"/new.txt", "new") }}
		}
		if err := w.service(came(moveFrom)).Apply(planned.ID); !errors.Is(err, change.ErrChanged) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("after %d: %v, %s", at, err, w.state(t, planned.ID))
		}
		lib := w.folders[model.RootLibrary]
		if names, err := scan.Every(w.folders, model.Place{Root: model.RootLibrary, Rel: moveFrom}); err != nil || len(names) != len(planned.Steps)+1 {
			t.Errorf("after %d: %q %v", at, names, err)
		}

		if err := os.Remove(filepath.Join(lib, moveFrom, "new.txt")); err != nil {
			t.Fatal(err)
		}
		again, err := w.good().Preview(planned, model.OriginOwner)
		if err == nil {
			err = w.good().Apply(again.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.service(came(moveTo)).Undo(again.ID); !errors.Is(err, change.ErrChanged) || w.state(t, again.ID) != model.StateApplied {
			t.Errorf("undo, after %d: %v, %s", at, err, w.state(t, again.ID))
		}
	}
}

// folderModes are the rights of all folders of the library.
func (w world) folderModes(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, sum := range w.library(t) {
		if sum != "folder" {
			continue
		}
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		at := info.Sys().(*syscall.Stat_t)
		out[strings.TrimPrefix(name, w.folders[model.RootLibrary])] = fmt.Sprint(info.Mode(), at.Uid, at.Gid)
	}
	return out
}

// Other programs write in the folders by their group: a folder made for a book
// gets the rights, the owner and the group of the one it comes from.
func TestMoveKeepsRights(t *testing.T) {
	w := newShelf(t)
	planned := w.moving(t, "discs")
	lib := w.folders[model.RootLibrary]
	for folder, mode := range map[string]os.FileMode{"Ann": 0o750, moveFrom: 0o775 | os.ModeSetgid, moveFrom + "/CD1": 0o770 | os.ModeSetgid, moveFrom + "/CD2": 0o711} {
		if os.Getuid() == 0 {
			if err := os.Chown(filepath.Join(lib, folder), 1234, 4321); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(filepath.Join(lib, folder), mode); err != nil {
			t.Fatal(err)
		}
	}
	before := w.folderModes(t)
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	after := w.folderModes(t)
	for to, from := range map[string]string{"/Ann/Rain": "/Ann", "/" + moveTo: "/" + moveFrom, "/" + moveTo + "/CD1": "/" + moveFrom + "/CD1", "/" + moveTo + "/CD2": "/" + moveFrom + "/CD2"} {
		if after[to] != before[from] {
			t.Errorf("%s: %s, was %s", to, after[to], before[from])
		}
	}
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.folderModes(t); !maps.Equal(got, before) {
		t.Errorf("after undo:\n%v\nwant\n%v", got, before)
	}
}

// own gives a folder of the library to another owner and group, as root can.
func (w world) own(t *testing.T, folder string, mode os.FileMode) {
	t.Helper()
	at := filepath.Join(w.folders[model.RootLibrary], folder)
	if os.Getuid() == 0 {
		if err := os.Chown(at, 1234, 4321); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(at, mode); err != nil {
		t.Fatal(err)
	}
}

// A new folder above the book stands for none: it is like the one it is made
// in, there and back, whatever the book's own rights are.
func TestMoveNewAuthor(t *testing.T) {
	const shared = 0o775 | os.ModeSetgid
	for to, bob := range map[string]bool{"Bob/a": false, "Bob/Series/a": false, "Bob/b": true} {
		w := newShelf(t)
		w.put(t, "Cid/Series/a/CD1/1.mp3", "one")
		w.own(t, ".", shared)
		w.own(t, "Cid", shared)
		w.own(t, "Cid/Series", shared)
		w.own(t, "Cid/Series/a", 0o750)
		if bob {
			w.put(t, "Bob/c/1.mp3", "another")
		}
		before := w.folderModes(t)
		w.moved(t, "Cid/Series/a", to)
		after := w.folderModes(t)
		if after["/"+to] != before["/Cid/Series/a"] {
			t.Errorf("%s: the book has %s", to, after["/"+to])
		}
		for _, folder := range []string{"/Bob", "/Bob/Series"} {
			if got, there := after[folder]; there && !bob && got != before["/Cid"] {
				t.Errorf("%s: %s has %s, want %s", to, folder, got, before["/Cid"])
			}
		}
		done, err := w.good().List(1)
		if err == nil {
			_, err = w.good().Undo(done[0].ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := w.folderModes(t); !maps.Equal(got, before) {
			t.Errorf("%s: after undo:\n%v\nwant\n%v", to, got, before)
		}
	}
}

// What another program puts in the place of a file that is moved keeps that one
// file away, and the owner reads which it is.
func TestMoveSameNameCame(t *testing.T) {
	w := newShelf(t)
	planned := w.moving(t, "m4b")
	before := w.exact(t)
	last := &addingWriter{Writer: w.writer(), after: len(planned.Steps) - 1, add: func() { w.put(t, moveFrom+"/desc.txt", "new") }}
	if err := w.service(last).Apply(planned.ID); err == nil {
		t.Fatal("done")
	}
	stuck, err := w.good().Get(planned.ID)
	if err != nil || stuck.State != model.StateStuck || !strings.Contains(stuck.Note, moveFrom+"/desc.txt") {
		t.Errorf("%s %q %v", stuck.State, stuck.Note, err)
	}
	if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], moveFrom, "desc.txt")); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Retry(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.exact(t); !maps.Equal(got, before) {
		t.Errorf("after the retry: %v", got)
	}
}

// A book lies in the one that is to move, and a change of it is stuck: its
// retry would put a file where the book no longer is.
func TestMoveAroundStuck(t *testing.T) {
	w := newShelf(t)
	w.put(t, moveFrom+"/N/desc.txt", "old")
	file := moveFrom + "/N/desc.txt"
	inner, err := w.good().Preview(plan.Rewrite("N", file, w.sum(t, model.Place{Root: model.RootLibrary, Rel: file}), "new", replaceTime), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	book := w.relocated(t, "m4b")
	book.Steps = append(book.Steps, model.Step{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: file}, To: model.Place{Root: model.RootLibrary, Rel: moveTo + "/N/desc.txt"}, FromSum: w.sum(t, model.Place{Root: model.RootLibrary, Rel: file})})
	planned, err := w.good().Preview(book, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := repos.NewChanges(w.db).Of(w.of).SetState(inner.ID, model.StateStuck, "x"); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrUnfinished) {
		t.Errorf("%v", err)
	}
}
