package library_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// marked are the tracks marked as instrumental, as "folder/name", sorted.
func (w world) marked(t *testing.T) string {
	t.Helper()
	folders, err := w.albums.Folders()
	if err != nil {
		t.Fatal(err)
	}
	store, out := repos.NewLyrics(w.db), []string{}
	for _, folder := range folders {
		marks, err := store.Marks(folder)
		if err != nil {
			t.Fatal(err)
		}
		for name := range marks {
			entry, err := w.albums.Entry(folder)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(entry.Tracks, func(tr model.TrackRow) bool { return tr.Name == name }) {
				out = append(out, folder+"/"+name)
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// marksWorld has the album "A/One" with a marked track 1, and another album.
func marksWorld(t *testing.T) world {
	t.Helper()
	w := newWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}, "TITLE": {"a"}})
	w.audio(t, "A/One/2.flac", model.Tags{"ALBUM": {"One"}, "TITLE": {"bb"}})
	w.audio(t, "B/Two/1.flac", model.Tags{"ALBUM": {"Two"}, "TITLE": {"ccc"}})
	w.rescan(t)
	w.mark(t, "A/One", "1.flac", model.Instrumental)
	return w
}

func (w world) mark(t *testing.T, folder, name string, singing model.Singing) {
	t.Helper()
	if err := repos.NewLyrics(w.db).SetMarks(folder, []string{name}, singing); err != nil {
		t.Fatal(err)
	}
}

func (w world) rescan(t *testing.T) {
	t.Helper()
	if _, err := w.library.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (w world) rename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.path(to)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.path(from), w.path(to)); err != nil {
		t.Fatal(err)
	}
}

// A file renamed outside Kontor is told by its size and time: it keeps the
// mark (Y-04), and the card counts it.
func TestMarkFollowsRename(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"file":   {"A/One/1.flac", "A/One/one.flac", "A/One/one.flac"},
		"folder": {"A/One", "A/Uno", "A/Uno/1.flac"},
		"both":   {"A/One/1.flac", "C/Uno/one.flac", "C/Uno/one.flac"},
	} {
		t.Run(name, func(t *testing.T) {
			w := marksWorld(t)
			w.rename(t, c.from, c.to)
			w.rescan(t)
			if got := w.marked(t); got != c.want {
				t.Errorf("marked %q, want %q", got, c.want)
			}
			cards, err := w.albums.Cards()
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, card := range cards {
				count += card.Instrumental
			}
			if count != 1 {
				t.Errorf("%d instrumental on the cards", count)
			}
		})
	}
}

// The scan that drops the old folder may come before the one that reads the
// new one.
func TestMarkFollowsAfterDrop(t *testing.T) {
	w := marksWorld(t)
	away := filepath.Join(t.TempDir(), "One")
	if err := os.Rename(w.path("A/One"), away); err != nil {
		t.Fatal(err)
	}
	w.rescan(t)
	if err := os.Rename(away, w.path("B/Uno")); err != nil {
		t.Fatal(err)
	}
	w.rescan(t)
	if got := w.marked(t); got != "B/Uno/1.flac" {
		t.Errorf("marked %q", got)
	}
}

// A file that was written since the mark was set is told by what it is now.
func TestMarkFollowsAfterWrite(t *testing.T) {
	w := marksWorld(t)
	w.audio(t, "A/One/1.flac", model.Tags{"ALBUM": {"One"}, "TITLE": {"written anew"}})
	w.rescan(t)
	w.rename(t, "A/One/1.flac", "A/One/one.flac")
	w.rescan(t)
	if got := w.marked(t); got != "A/One/one.flac" {
		t.Errorf("marked %q", got)
	}
}

// copied lays a copy of the marked track beside "B/Two" that kept the time.
func (w world) copied(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(w.path("A/One/1.flac"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(w.path("A/One/1.flac"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path("B/Two/copy.flac"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(w.path("B/Two/copy.flac"), info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	w.rescan(t)
}

// A copy that kept the time is the same file, and instrumental too.
func TestMarkOfCopy(t *testing.T) {
	w := marksWorld(t)
	w.copied(t)
	if got := w.marked(t); got != "A/One/1.flac, B/Two/copy.flac" {
		t.Errorf("marked %q", got)
	}
}

// A mark taken back leaves that of a copy, and reading all anew does not bring
// it back from there.
func TestMarkTakenBackOfCopy(t *testing.T) {
	w := marksWorld(t)
	w.copied(t)
	w.mark(t, "A/One", "1.flac", model.Sung)
	if _, err := w.library.Rebuild(t.Context(), func(scan func() error) error { return scan() }); err != nil {
		t.Fatal(err)
	}
	if got := w.marked(t); got != "B/Two/copy.flac" {
		t.Errorf("marked %q", got)
	}
}

// A mark the owner took back stays away, though a folder that is gone still
// has it.
func TestMarkTakenBackStays(t *testing.T) {
	w := marksWorld(t)
	w.rename(t, "A/One", "A/Uno")
	w.rescan(t)
	w.mark(t, "A/Uno", "1.flac", model.Sung)
	w.rename(t, "A/Uno/1.flac", "A/Uno/one.flac")
	w.rescan(t)
	if got := w.marked(t); got != "" {
		t.Errorf("marked %q", got)
	}
}

// Another size or time is another file.
func TestMarkNeedsSameStamp(t *testing.T) {
	for name, alter := range map[string]func(info os.FileInfo, path string) error{
		"size": func(info os.FileInfo, path string) error {
			if err := os.Truncate(path, info.Size()+1); err != nil {
				return err
			}
			return os.Chtimes(path, info.ModTime(), info.ModTime())
		},
		"time": func(info os.FileInfo, path string) error {
			return os.Chtimes(path, info.ModTime(), info.ModTime().Add(1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := marksWorld(t)
			w.rename(t, "A/One/1.flac", "A/One/one.flac")
			info, err := os.Stat(w.path("A/One/one.flac"))
			if err != nil {
				t.Fatal(err)
			}
			if err := alter(info, w.path("A/One/one.flac")); err != nil {
				t.Fatal(err)
			}
			w.rescan(t)
			if got := w.marked(t); got != "" {
				t.Errorf("marked %q", got)
			}
		})
	}
}
