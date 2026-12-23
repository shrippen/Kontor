package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// shelves are folders for libraries besides the music, whose names a test
// changes in kontor.yaml.
type shelves struct {
	t     *testing.T
	music string
	base  string
	yaml  string // without libraries
}

func newShelves(t *testing.T) shelves {
	t.Helper()
	folders := testkit.Folders(t)
	config(t, folders, false)
	return shelves{t: t, music: folders[model.RootLibrary], base: t.TempDir(), yaml: string(readFile(t, filepath.Join(os.Getenv(configEnv), "kontor.yaml")))}
}

// folder is the path of the folder of this letter.
func (s shelves) folder(letter string) string { return filepath.Join(s.base, letter) }

// book is the file of the book in each filled folder.
const book = "Author/Book/1.m4b"

// make makes a folder; fill puts a book of its own in it.
func (s shelves) make(letter string, fill bool) {
	s.t.Helper()
	if err := os.Mkdir(s.folder(letter), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if fill {
		testkit.Audio(s.t, filepath.Join(s.folder(letter), book), model.Tags{model.TagTitle: {letter}})
	}
}

// name writes the libraries, each as "name=letter of its folder".
func (s shelves) name(libraries ...string) {
	s.t.Helper()
	text := s.yaml + "\nlibraries:\n"
	for _, library := range libraries {
		name, letter, _ := strings.Cut(library, "=")
		text += fmt.Sprintf("  - { name: %s, kind: audiobook, library: %s, trash: %s-trash, %s }\n", name, s.folder(letter), s.folder(letter), bookPaths)
	}
	settingsText(s.t, func(string) string { return text })
}

// adopt is the command; its error must hold every text of want, none
// without any.
func (s shelves) adopt(library string, want ...string) {
	s.t.Helper()
	args := []string{"adopt"}
	if library != model.MusicLibrary {
		args = append(args, library)
	}
	err := run(context.Background(), args, io.Discard)
	if len(want) == 0 && err != nil {
		s.t.Errorf("adopt %q: %v", library, err)
	}
	for _, text := range want {
		if err == nil || !strings.Contains(err.Error(), text) {
			s.t.Errorf("adopt %q: %v, want %q", library, err, text)
		}
	}
	s.unique()
}

// unique makes sure no mark is known under two names.
func (s shelves) unique() {
	s.t.Helper()
	a := s.open()
	defer a.db.Close()
	var twice int
	if err := a.db.QueryRow("SELECT count(*) - count(DISTINCT value) FROM meta WHERE name = 'library' OR name LIKE 'library:%'").Scan(&twice); err != nil || twice != 0 {
		s.t.Errorf("%d marks have a second name %v", twice, err)
	}
}

func (s shelves) open() *app {
	s.t.Helper()
	a, err := open()
	if err != nil {
		s.t.Fatal(err)
	}
	return a
}

// writes says whether each library may write now.
func (s shelves) writes(want bool, libraries ...string) {
	s.t.Helper()
	a := s.open()
	defer a.db.Close()
	for _, library := range libraries {
		if err := a.libraries[library].Writable(); (err == nil) != want {
			s.t.Errorf("%q writes: %v, want %v", library, err, want)
		}
	}
}

// refuses makes sure a library may not write now, for a reason that holds
// every text of want.
func (s shelves) refuses(library string, want ...string) {
	s.t.Helper()
	a := s.open()
	defer a.db.Close()
	err := a.libraries[library].Writable()
	for _, text := range want {
		if err == nil || !strings.Contains(err.Error(), text) {
			s.t.Errorf("%q writes: %v, want %q", library, err, text)
		}
	}
}

// change stores a change of a library in a state, which has put the book into
// the folder dir, and returns a function that moves it on.
func (s shelves) change(library, dir string, state model.ChangeState) (move func(model.ChangeState)) {
	s.t.Helper()
	a := s.open()
	defer a.db.Close()
	log := repos.NewChanges(a.db).Of(library)
	id, err := log.Add(model.Change{Kind: model.ChangeImport, Title: "book", Folder: "Author/Book", State: state, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "auto/1.m4b"}, To: model.Place{Root: model.RootLibrary, Rel: book}}}})
	if err != nil {
		s.t.Fatal(err)
	}
	if err := log.MarkDone(id, 0, model.ContentSum(string(readFile(s.t, filepath.Join(dir, book))))); err != nil {
		s.t.Fatal(err)
	}
	return func(state model.ChangeState) {
		s.t.Helper()
		a := s.open()
		defer a.db.Close()
		if err := repos.NewChanges(a.db).SetState(id, state, ""); err != nil {
			s.t.Fatal(err)
		}
	}
}

// The old name of a library is free for another folder, whichever of the two
// is adopted first. An empty one could be an empty mount point: it gets the
// name only once the first folder was adopted under its new one.
func TestAdoptOldNameAgain(t *testing.T) {
	for _, fill := range []bool{false, true} {
		for _, c := range []struct {
			name  string
			steps func(s shelves)
		}{
			{"later", func(s shelves) {
				s.name("novels=a")
				s.adopt("novels")
				s.name("novels=a", "books=b")
				s.adopt("books")
			}},
			{"at once", func(s shelves) {
				s.name("novels=a", "books=b")
				s.adopt("novels")
				s.adopt("books")
			}},
			{"at once from the old name", func(s shelves) {
				s.name("novels=a", "books=b")
				s.adopt("books")
				s.adopt("novels")
			}},
		} {
			if !fill && c.name != "later" {
				continue // see TestAdoptOldNameEmpty
			}
			t.Run(fmt.Sprintf("%s filled %v", c.name, fill), func(t *testing.T) {
				s := newShelves(t)
				s.make("a", true)
				s.make("b", fill)
				s.name("books=a")
				s.adopt("books")

				c.steps(s)
				s.writes(true, "books", "novels", model.MusicLibrary)
				s.name("books=a", "novels=b")
				s.writes(false, "books", "novels")
			})
		}
	}
}

// A name given to an empty folder while the first folder has a new name, all
// at once, looks like a copy of a library that is not mounted.
func TestAdoptOldNameEmpty(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.make("b", false)
	s.name("books=a")
	s.adopt("books")

	s.name("novels=a", "books=b")
	s.adopt("novels", `"books"`, "mount", "another name")
	s.adopt("books", `"books"`, "mounted", "not used yet")
	s.writes(false, "novels", "books")
	s.refuses("books", "mounted", "not used yet")

	s.name("novels=a", "poems=b")
	s.adopt("novels")
	s.adopt("poems")
	s.writes(true, "novels", "poems")
}

// A library that is not mounted keeps its mark, also when a copy of it is
// in kontor.yaml: neither its empty folder nor the copy is taken for it.
func TestAdoptUnmountedWithCopy(t *testing.T) {
	for _, library := range []string{model.MusicLibrary, "books"} {
		t.Run("library "+library, func(t *testing.T) {
			s := newShelves(t)
			testkit.Audio(t, filepath.Join(s.music, "Ann/Fog/1.flac"), nil)
			s.make("a", true)
			s.name("books=a")
			s.adopt("books")
			folder := s.folder("a")
			if library == model.MusicLibrary {
				folder = s.music
			}
			if err := os.CopyFS(s.folder("copy"), os.DirFS(folder)); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(folder, folder+"-away"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(folder, 0o755); err != nil {
				t.Fatal(err)
			}

			s.name("books=a", "copy=copy")
			s.adopt(library, "is it mounted?")
			s.adopt("copy", "mount", scan.MarkName)
			s.writes(false, library, "copy")
			if exists(filepath.Join(folder, scan.MarkName)) {
				t.Error("a mark was written into the empty mount point")
			}

			if err := os.Remove(folder); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(folder+"-away", folder); err != nil {
				t.Fatal(err)
			}
			s.writes(true, library)
			if err := os.Remove(filepath.Join(s.folder("copy"), scan.MarkName)); err != nil {
				t.Fatal(err)
			}
			s.adopt("copy")
			s.writes(true, library, "copy")
		})
	}
}

// A folder without a mark is not taken for the one an open change began in,
// unless a file of the change lies there.
func TestAdoptLostMarkOpenChange(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.make("b", true)
	s.name("books=a")
	s.adopt("books")
	s.change("books", s.folder("a"), model.StateRunning)

	s.name("books=b")
	s.adopt("books", "change 1", "not used yet")
	s.writes(false, "books")
	if exists(filepath.Join(s.folder("b"), scan.MarkName)) {
		t.Error("the other folder got a mark")
	}

	// The way out the message names.
	s.name("poems=b")
	s.adopt("poems")
	s.writes(true, "poems")
}

// takeOut stores a change of a library that is to move the book of the folder
// dir to the trash and has not yet.
func (s shelves) takeOut(library, dir string, state model.ChangeState) {
	s.t.Helper()
	a := s.open()
	defer a.db.Close()
	_, err := repos.NewChanges(a.db).Of(library).Add(model.Change{Kind: model.ChangeUndo, Title: "book", Folder: "Author/Book", State: state, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepMove, From: model.Place{Root: model.RootLibrary, Rel: book}, To: model.Place{Root: model.RootTrash, Rel: book},
			FromSum: model.ContentSum(string(readFile(s.t, filepath.Join(dir, book))))}}})
	if err != nil {
		s.t.Fatal(err)
	}
}

// loseMark removes the mark of a folder.
func (s shelves) loseMark(dir string) {
	s.t.Helper()
	if err := os.Remove(filepath.Join(dir, scan.MarkName)); err != nil {
		s.t.Fatal(err)
	}
}

// A file an open change has yet to take out of the library shows its folder
// too, whichever of the open changes it belongs to.
func TestAdoptLostMarkTakingOut(t *testing.T) {
	for _, library := range []string{model.MusicLibrary, "books"} {
		t.Run("library "+library, func(t *testing.T) {
			s := newShelves(t)
			testkit.Audio(t, filepath.Join(s.music, book), model.Tags{model.TagTitle: {"music"}})
			s.make("a", true)
			s.make("b", true)
			s.name("books=a")
			s.adopt("books")
			folder := s.folder("a")
			if library == model.MusicLibrary {
				folder = s.music
			}
			// The first shows nothing: its file is of no folder here.
			s.takeOut(library, s.folder("b"), model.StateStuck)
			s.loseMark(folder)
			s.adopt(library, "change 1")
			s.takeOut(library, folder, model.StateStuck)
			s.adopt(library)
			s.writes(true, library)
		})
	}
}

// Adopted under a new name without its mark, a library has another one when
// it comes back to the old name for its open change. The message says how.
func TestAdoptBackWithOtherMark(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.make("b", true)
	s.name("books=a")
	s.adopt("books")
	s.change("books", s.folder("a"), model.StateStuck)
	s.loseMark(s.folder("a"))
	s.name("novels=a")
	s.adopt("novels")

	s.name("books=a")
	s.adopt("books", "change 1", scan.MarkName)
	s.loseMark(s.folder("a"))
	s.adopt("books")
	s.writes(true, "books")
}

// The copy of a folder with an open change is not taken for it, though the
// files of the change lie there too.
func TestAdoptCopyWithOpenChange(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.name("books=a")
	s.adopt("books")
	s.change("books", s.folder("a"), model.StateStuck)
	if err := os.CopyFS(s.folder("b"), os.DirFS(s.folder("a"))); err != nil {
		t.Fatal(err)
	}
	s.loseMark(s.folder("b"))
	s.name("books=a", "copy=b")
	s.adopt("copy")

	for _, names := range [][]string{{"books=b", "copy=a"}, {"books=b"}} {
		s.name(names...)
		s.adopt("books", "change 1")
		s.writes(false, "books")
	}
}

// A renamed library that may not be mounted: the message says so before it
// names the command.
func TestRenamedUnmounted(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.make("b", false)
	s.name("books=a")
	s.adopt("books")
	s.name("novels=b")
	s.refuses("novels", "empty", "mounted", `kontor adopt "novels"`)
	s.name("novels=a")
	s.refuses("novels", "not adopted", `kontor adopt "novels"`)
}

// The disk of the music is lost while a change is open: what the message
// says is possible.
func TestAdoptMusicOpenChange(t *testing.T) {
	s := newShelves(t)
	testkit.Audio(t, filepath.Join(s.music, book), nil)
	s.make("a", true)
	s.name("books=a")
	s.adopt("books")
	s.change(model.MusicLibrary, s.music, model.StateStuck)
	if err := os.WriteFile(filepath.Join(s.music, scan.MarkName), []byte("another\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s.adopt(model.MusicLibrary, "change 1 of the music", `"library:"`, `without "libraries:"`)
	settingsText(t, func(string) string { return s.yaml })
	s.adopt(model.MusicLibrary)
	s.writes(true, model.MusicLibrary)
}

// Back under its old name a library is adopted again before it writes.
func TestAdoptBackToOldName(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.name("books=a")
	s.adopt("books")
	s.name("novels=a")
	s.adopt("novels")
	end := s.change("novels", s.folder("a"), model.StateRunning)

	s.name("books=a")
	s.writes(false, "books")
	s.adopt("books", `"novels"`)
	s.writes(false, "books")
	end(model.StateApplied)
	s.adopt("books")
	s.writes(true, "books")
}

// Two libraries change their names with each other.
func TestAdoptSwappedNames(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.make("b", true)
	s.name("books=a", "dramas=b")
	s.adopt("books")
	s.adopt("dramas")

	s.name("books=b", "dramas=a")
	s.refuses("books", `kontor adopt "books"`)
	s.refuses("dramas", `kontor adopt "dramas"`)
	end := s.change("dramas", s.folder("b"), model.StateStuck) // it is of folder b
	s.adopt("books", `"dramas"`, "kontor retry")
	s.adopt("dramas", `"dramas"`, "kontor retry", "not used yet")
	end(model.StateFailed)
	s.adopt("books")
	s.adopt("dramas")
	s.writes(true, "books", "dramas")
}

// A change that is not over keeps its folder under the name it began with.
func TestAdoptWaitsForOpenChange(t *testing.T) {
	for _, state := range model.OpenStates {
		t.Run(string(state), func(t *testing.T) {
			s := newShelves(t)
			s.make("a", true)
			s.make("b", true)
			s.name("books=a")
			s.adopt("books")
			end := s.change("books", s.folder("a"), state)

			s.name("novels=a", "books=b")
			s.adopt("novels", "change 1", `"books"`, "kontor.yaml", "kontor retry 1")
			s.adopt("books", "change 1", `"books"`, "kontor.yaml", "kontor retry 1")
			s.writes(false, "novels", "books")

			// Its mark may get lost meanwhile.
			s.name("books=a")
			if err := os.Remove(filepath.Join(s.folder("a"), scan.MarkName)); err != nil {
				t.Fatal(err)
			}
			s.adopt("books")

			end(model.StateFailed)
			s.name("novels=a", "books=b")
			s.adopt("novels")
			s.adopt("books")
			s.writes(true, "novels", "books")
		})
	}
}

// A link to the folder of another library is refused also when that folder
// has no mark, and nothing is written into it.
func TestAdoptLinkWithoutMark(t *testing.T) {
	s := newShelves(t)
	testkit.Audio(t, filepath.Join(s.music, "Ann/Fog/1.flac"), nil)
	s.make("a", true)
	s.name("books=a")
	s.adopt("books")
	for owner, folder := range map[string]string{"the music": s.music, `"books"`: s.folder("a")} {
		mark := filepath.Join(folder, scan.MarkName)
		if err := os.Remove(mark); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(folder, s.folder("link")); err != nil {
			t.Fatal(err)
		}
		s.name("books=a", "new=link")
		s.writes(false, "new")
		s.adopt("new", owner, "kontor.yaml")
		if exists(mark) {
			t.Errorf("a mark was written into the folder of %s", owner)
		}
		if err := os.Remove(s.folder("link")); err != nil {
			t.Fatal(err)
		}
	}
	s.name("books=a")
	s.adopt("books")
	s.adopt(model.MusicLibrary)
	s.writes(true, "books", model.MusicLibrary)
}

// A copy of a library brings its mark along: adopt says how to tell them apart.
func TestAdoptCopy(t *testing.T) {
	s := newShelves(t)
	s.make("a", true)
	s.name("books=a")
	s.adopt("books")
	if err := os.CopyFS(s.folder("b"), os.DirFS(s.folder("a"))); err != nil {
		t.Fatal(err)
	}
	s.name("books=a", "copy=b")
	s.adopt("copy", `"books"`, scan.MarkName)
	if err := os.Remove(filepath.Join(s.folder("b"), scan.MarkName)); err != nil {
		t.Fatal(err)
	}
	s.adopt("copy")
	s.writes(true, "books", "copy")
}

// The folder of another library that is gone or does not answer does not
// keep the music from being adopted. A library with a name waits for it: it
// may be the folder that name had before.
func TestAdoptOtherOutOfReach(t *testing.T) {
	for name, away := range map[string]func(s shelves){
		"gone": func(s shelves) {
			if err := os.Rename(s.folder("a"), s.folder("a-away")); err != nil {
				s.t.Fatal(err)
			}
		},
		// Reading a pipe nobody writes to never ends, as with a dead share.
		"silent": func(s shelves) {
			mark := filepath.Join(s.folder("a"), scan.MarkName)
			if err := os.Remove(mark); err != nil {
				s.t.Fatal(err)
			}
			if err := syscall.Mkfifo(mark, 0o600); err != nil {
				s.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newShelves(t)
			testkit.Audio(t, filepath.Join(s.music, "Ann/Fog/1.flac"), nil)
			s.make("a", true)
			s.make("b", true)
			s.name("books=a")
			s.adopt("books")
			mark := readFile(t, filepath.Join(s.folder("a"), scan.MarkName))
			away(s)
			if err := os.Remove(filepath.Join(s.music, scan.MarkName)); err != nil {
				t.Fatal(err)
			}

			s.name("novels=a", "books=b")
			s.adopt(model.MusicLibrary)
			s.writes(true, model.MusicLibrary)
			s.adopt("books", `"novels"`)

			// The mark of a library that cannot be looked at is not taken.
			if err := os.WriteFile(filepath.Join(s.folder("b"), scan.MarkName), mark, 0o600); err != nil {
				t.Fatal(err)
			}
			s.name("books=a", "novels=b")
			s.adopt("novels", `"books"`, "cannot be read")
		})
	}
}
