package books

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// flawed makes sure a book is on the list with its reason, and fog without one.
func (w intake) flawed(t *testing.T, folder string, problem model.BookProblem) Arrival {
	t.Helper()
	list, err := w.Arrivals()
	if err != nil {
		t.Fatal(err)
	}
	fog := func(a Arrival) bool { return a.Folder == fogFolder && a.Problem == "" }
	if !slices.ContainsFunc(list, fog) {
		t.Errorf("%q holds up the others", folder)
	}
	i := slices.IndexFunc(list, func(a Arrival) bool { return a.Folder == folder })
	if i < 0 {
		t.Errorf("%q is not told", folder)
		return Arrival{}
	}
	if list[i].Problem != problem {
		t.Errorf("%q: problem %q", folder, list[i].Problem)
	}
	if err := w.AskPreview(folder, typed(fogBook)); !errors.Is(err, ErrProblem) {
		t.Errorf("%q: a preview: %v", folder, err)
	}
	return list[i]
}

// rows counts the books on the list; one that is away is not on it.
func (w intake) rows(t *testing.T) (n int) {
	t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM waiting_books WHERE gone = 0").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A name in an old encoding, of the book or of a folder in it, is told; the
// row goes with the folder.
func TestPassBadFolder(t *testing.T) {
	for _, name := range []string{"B\xfccher/1.m4b", "B/CD\xfc/1.mp3"} {
		w := newIntake(t)
		w.fog(t)
		folder := "auto/Audiobooks/" + strings.Split(name, "/")[0]
		if err := os.MkdirAll(path.Dir(w.path("auto/Audiobooks/"+name)), 0o755); err != nil {
			t.Skip("the file system wants UTF-8")
		}
		sound := w.path("auto/Audiobooks/sound" + path.Ext(name))
		testkit.Audio(t, sound, nil)
		if err := os.Rename(sound, w.path("auto/Audiobooks/"+name)); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		w.flawed(t, folder, model.BookName)
		w.pass(t)
		if err := os.RemoveAll(w.path(folder)); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		if n := w.rows(t); n != 1 {
			t.Errorf("%q: %d rows once it is gone", name, n)
		}
	}
}

// What is neither file nor folder, or a link, hidden or not, cannot go to the
// trash as it is: the book says so and the others go on.
func TestPassOddFile(t *testing.T) {
	const folder = "auto/Audiobooks/C"
	for _, name := range []string{".rest/pipe", "CD2/pipe", "link"} {
		w := newIntake(t)
		w.fog(t)
		testkit.Audio(t, w.path(folder+"/1.mp3"), nil)
		odd := w.path(folder + "/" + name)
		if err := os.MkdirAll(path.Dir(odd), 0o755); err != nil {
			t.Fatal(err)
		}
		err := syscall.Mkfifo(odd, 0o644)
		if name == "link" {
			err = errors.Join(os.Remove(odd), os.Symlink("1.mp3", odd))
		}
		if err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		if found := w.flawed(t, folder, model.BookUnread); found.Audio != 1 {
			t.Errorf("%s: %d audio files named", name, found.Audio)
		}
		if err := os.Remove(odd); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		if found := w.arrival(t, folder); found.Problem != "" || len(found.Files) != 1 {
			t.Errorf("%s: gone, but %q, %d files", name, found.Problem, len(found.Files))
		}
	}
}

// A book that is a link itself is told too.
func TestPassLinkedBook(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	if err := os.Symlink("Fog", w.path("auto/Audiobooks/Link")); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.flawed(t, "auto/Audiobooks/Link", model.BookUnread)
}

// A folder nobody may read holds up neither the other books nor the clearing
// of the work folder, and costs its book nothing.
func TestPassUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	const folder = "auto/Audiobooks/C"
	for _, name := range []string{".Trash", "CD2", "."} {
		w := newIntake(t)
		testkit.Audio(t, w.path(folder+"/1.mp3"), nil)
		shut := w.path(folder + "/" + name)
		if err := os.MkdirAll(shut, 0o755); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		book := w.planned(t, folder, fogBook)
		w.fog(t)
		left := path.Join(w.folders[novels][model.RootWork], strings.Repeat("0", 32))
		if err := os.MkdirAll(left, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
		if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		w.idle(t)
		w.flawed(t, folder, model.BookUnread)
		if err := w.AskStore(folder, book.Change.ID); !errors.Is(err, ErrProblem) {
			t.Errorf("%s: stored: %v", name, err)
		}
		if _, err := os.Stat(left); err == nil {
			t.Errorf("%s: the work folder is not cleared", name)
		}

		if err := os.Chmod(shut, 0o755); err != nil {
			t.Fatal(err)
		}
		w.pass(t)
		if found := w.arrival(t, folder); found.Problem != "" || found.Plan != book.Plan || found.Draft == nil {
			t.Errorf("%s: readable again, but %q, plan %d", name, found.Problem, found.Plan)
		}
	}
}

// The folder of a whole library is shut: it is told, its books stay on the
// list, and the other library goes on.
func TestPassLibraryUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newIntake(t)
	sea := "auto/AudioDrama/Sea"
	testkit.Audio(t, w.path(sea+"/1.mp3"), nil)
	w.pass(t)
	w.fog(t)
	shut := w.path("auto/AudioDrama")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Error(err)
	}
	w.idle(t)
	w.flawed(t, "auto/AudioDrama", model.BookUnread)
	w.arrival(t, sea)
}

// vanishing removes a folder while another book is read.
type vanishing struct{ folder string }

func (v vanishing) Chapters(context.Context, string) ([]model.Chapter, error) {
	return nil, os.RemoveAll(v.folder)
}

func TestPassVanishing(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	testkit.Audio(t, w.path("auto/Audiobooks/A/1.m4b"), nil)
	w.UseChapters(vanishing{w.path(fogFolder)})
	w.pass(t)
	w.pass(t)
	if list, err := w.Arrivals(); err != nil || len(list) != 1 || list[0].Problem != "" {
		t.Errorf("%d books, %v", len(list), err)
	}
}

// Names that mean something to a pattern, a statement or a list of files go
// all the way: preview, library, back.
func TestOddNames(t *testing.T) {
	for _, name := range []string{"100% _a_", "O'Fog; \"x\"", "two\nlines", "back\\slash", "#1 ?&=", " Fog ", strings.Repeat("ü", 127)} {
		w := newIntake(t)
		folder := "auto/Audiobooks/" + name
		testkit.Audio(t, w.path(folder+"/1 "+name[:min(len(name), 40)]+".mp3"), nil)
		testkit.Audio(t, w.path(folder+"/CD2/2.mp3"), nil)
		write(t, w.path(folder+"/.rest/x"), "x")
		if err := os.WriteFile(w.path(folder+"/._\xfc"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		testkit.Audio(t, w.path("auto/Audiobooks/100x yay/1.m4b"), nil) // what "100% _a_" would match
		inbox := w.tree(t, novels, model.RootInbox)
		w.pass(t)
		book := w.planned(t, folder, fogBook)
		w.stored(t, book)
		w.pass(t)
		if _, err := w.changes[novels].Undo(book.Change.ID); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		w.pass(t)
		if found := w.arrival(t, folder); found.Problem != "" || len(w.tree(t, novels, model.RootInbox)) != len(inbox) {
			t.Errorf("%q: %q after the undo", name, found.Problem)
		}
		if n := w.rows(t); n != 2 {
			t.Errorf("%q: %d rows", name, n)
		}
	}
}

// While the reason stays the same the files are kept up to date, and nothing
// is written while they are.
func TestPassFlawFiles(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.planned(t, fogFolder, fogBook)
	if err := os.Symlink("nowhere", w.path(fogFolder+"/link")); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if err := os.RemoveAll(w.path(fogFolder + "/CD1")); err != nil {
		t.Fatal(err)
	}
	write(t, w.path(fogFolder+"/CD1"), "a file in its place")
	testkit.Audio(t, w.path(fogFolder+"/CD3/7.mp3"), nil)
	write(t, w.path(fogFolder+"/.rest/x"), "x")
	w.pass(t)

	found := w.arrival(t, fogFolder)
	var files []string
	for _, file := range found.Files {
		files = append(files, file.Name)
	}
	if want := []string{"CD2/1.mp3", "CD3/7.mp3", "CD1", "cover.jpg"}; !slices.Equal(files, want) || found.Audio != 2 || !slices.Equal(found.Hidden, []string{".rest/x"}) {
		t.Errorf("files %q, %d of them audio, hidden %q", files, found.Audio, found.Hidden)
	}
	if found.Problem != model.BookUnread || found.Plan != 0 || found.Draft == nil {
		t.Errorf("problem %q, plan %d, draft %v", found.Problem, found.Plan, found.Draft)
	}

	if _, err := w.db.Exec("CREATE TRIGGER still BEFORE UPDATE ON waiting_books BEGIN SELECT raise(ABORT, 'written again'); END"); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
}

// The library has another name now: a preview for the old one is of no use.
func TestPassFlawOtherLibrary(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.planned(t, fogFolder, fogBook)
	if _, err := w.db.Exec("UPDATE waiting_books SET library = 'before'"); err != nil {
		t.Fatal(err)
	}
	link := w.path(fogFolder + "/link")
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if found := w.arrival(t, fogFolder); found.Change != nil || found.Plan != 0 || found.Problem != "" || found.Draft == nil {
		t.Errorf("plan %d, problem %q, draft %v", found.Plan, found.Problem, found.Draft)
	}
}

// The folder of a library is a link to nothing, as when a disk is not mounted:
// it is told, and its books stay on the list.
func TestPassDanglingLibrary(t *testing.T) {
	w := newIntake(t)
	sea := "auto/AudioDrama/Sea"
	testkit.Audio(t, w.path(sea+"/1.mp3"), nil)
	w.fog(t)
	w.pass(t)
	top := w.path("auto/AudioDrama")
	if err := errors.Join(os.RemoveAll(top), os.Symlink("nowhere", top)); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.flawed(t, "auto/AudioDrama", model.BookUnread)
	w.arrival(t, sea)
}
