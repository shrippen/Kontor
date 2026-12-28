package originals

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// tone writes silent sound of this many seconds, by ffmpeg with these options.
func tone(t *testing.T, path string, seconds int, options ...string) {
	t.Helper()
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-v", "error", "-f", "lavfi", "-i", "anullsrc=r=22050:cl=mono"}
	args = append(append(args, options...), "-t", strconv.Itoa(seconds), path)
	if out, err := exec.Command(ffmpeg.Program, args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
}

// originalsOf is a service with a library and a folder of originals, on one database.
func originalsOf(t *testing.T) (s site, library, backup string) {
	t.Helper()
	folders, d := testkit.Folders(t), testkit.Database(t)
	folders[model.RootBackup] = t.TempDir()
	s = siteOf(libraryOn(d, novels, folders))
	s.UseOriginals(repos.NewOriginals(d), folders)
	return s, folders[model.RootLibrary], folders[model.RootBackup]
}

func readOriginals(t *testing.T, s site, want int) []string {
	t.Helper()
	read, err := s.ScanOriginals(context.Background())
	if err != nil || read != want {
		t.Fatalf("scan: %d read, %v, want %d", read, err, want)
	}
	found, err := s.Originals()
	if err != nil {
		t.Fatal(err)
	}
	return toldMatches(found)
}

// A book joined from three files is found by its chapters on their borders.
// Only new and changed originals are read, gone ones leave, nothing is written.
func TestScanOriginals(t *testing.T) {
	s, library, backup := originalsOf(t)
	chapters, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s.UseChapters(chapters)

	// Chapters at 0, 3 and 8 seconds of 15.
	meta := filepath.Join(t.TempDir(), "meta")
	text := ";FFMETADATA1\n"
	for _, c := range [][2]string{{"0", "3"}, {"3", "8"}, {"8", "15"}} {
		text += "[CHAPTER]\nTIMEBASE=1/1\nSTART=" + c[0] + "\nEND=" + c[1] + "\ntitle=c" + c[0] + "\n"
	}
	write(t, meta, text)
	tone(t, filepath.Join(library, "Zed/Fog/Fog.m4b"), 15, "-i", meta, "-map_metadata", "1", "-map", "0:a")
	for i, seconds := range []int{3, 5, 7} {
		// In two folders, as of two discs.
		tone(t, filepath.Join(backup, "Fog", []string{"CD1/1.mp3", "CD1/2.mp3", "CD2/1.mp3"}[i]), seconds)
	}
	write(t, filepath.Join(backup, "Fog/cover.jpg"), string(testkit.Cover(t)))
	write(t, filepath.Join(backup, "notes.txt"), "no book")
	write(t, filepath.Join(backup, ".Trash-1000/x.mp3"), "hidden")
	write(t, filepath.Join(backup, ".kontor-open-7"), "")
	write(t, filepath.Join(backup, "lost+found/x"), "")
	scanned(t, s, books.Result{Books: 1, Read: 1})
	before := testkit.Tree(t, backup)

	want := []string{"Fog sure  Zed/Fog", "notes.txt none noaudio"}
	if got := readOriginals(t, s, 2); !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := readOriginals(t, s, 0); !slices.Equal(got, want) {
		t.Errorf("again: %q", got)
	}
	if !maps.Equal(testkit.Tree(t, backup), before) {
		t.Error("the scan changed files")
	}
	stored, err := s.backup.store.All()
	if err != nil || len(stored) != 2 || stored[0].Files[0].Name != "CD1/1.mp3" || stored[0].Files[3].Name != "cover.jpg" || stored[0].Files[1].Length.Seconds() < 4.9 {
		t.Errorf("stored: %+v, %v", stored, err)
	}

	tone(t, filepath.Join(backup, "Ann - Sea.flac"), 2)
	write(t, filepath.Join(backup, "Fog/desc.txt"), "Wet.")
	if err := os.Remove(filepath.Join(backup, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	want = []string{"Ann - Sea.flac none nobook", "Fog sure  Zed/Fog"}
	if got := readOriginals(t, s, 2); !slices.Equal(got, want) {
		t.Errorf("changed: %q, want %q", got, want)
	}
}

// An MP3 without the head that counts its frames has a guessed length.
func TestScanGuessedLength(t *testing.T) {
	s, _, backup := originalsOf(t)
	tone(t, filepath.Join(backup, "x/counted.mp3"), 2)
	tone(t, filepath.Join(backup, "x/guessed.mp3"), 2, "-write_xing", "0")
	tone(t, filepath.Join(backup, "x/raw.aac"), 2)
	tone(t, filepath.Join(backup, "x/exact.m4a"), 2)
	readOriginals(t, s, 1)

	stored, err := s.backup.store.All()
	if err != nil {
		t.Fatal(err)
	}
	guessed := map[string]bool{}
	for _, file := range stored[0].Files {
		guessed[file.Name] = file.Estimated
	}
	if want := map[string]bool{"counted.mp3": false, "guessed.mp3": true, "raw.aac": true, "exact.m4a": false}; !maps.Equal(guessed, want) {
		t.Errorf("guessed: %v", guessed)
	}
}

// What cannot be heard or moved is told of its original.
func TestScanOddOriginals(t *testing.T) {
	s, library, backup := originalsOf(t)
	testkit.Audio(t, filepath.Join(library, "Ann/Fog/Fog.m4b"), nil)
	write(t, filepath.Join(backup, "broken/1.mp3"), "no sound")
	write(t, filepath.Join(backup, "half/"+model.OwnPrefix+"1.mp3"), "half")
	write(t, filepath.Join(backup, "link/cover.jpg"), "x")
	for name, target := range map[string]string{"link/1.mp3": filepath.Join(library, "Ann/Fog/Fog.m4b"), "linked": library} {
		if err := os.Symlink(target, filepath.Join(backup, name)); err != nil {
			t.Fatal(err)
		}
	}

	want := []string{"broken unsure broken", "half unsure own", "link unsure odd", "linked unsure odd"}
	if got := readOriginals(t, s, 4); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := readOriginals(t, s, 0); !slices.Equal(got, want) {
		t.Errorf("again: %q", got)
	}
}

// What there is no right to is told, and a file that could not be read is read
// again.
func TestScanShutOriginal(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s, _, backup := originalsOf(t)
		write(t, filepath.Join(backup, "Fog/CD1/1.mp3"), "x")
		testkit.Close(t, filepath.Join(backup, "Fog/CD1"))
		if got := readOriginals(t, s, 1); !slices.Equal(got, []string{"Fog unsure shut"}) {
			t.Errorf("%q", got)
		}

		write(t, filepath.Join(backup, "Sea.mp3"), "x")
		if err := os.Chmod(filepath.Join(backup, "Sea.mp3"), 0); err != nil {
			t.Fatal(err)
		}
		want := []string{"Fog unsure shut", "Sea.mp3 unsure broken"}
		for range 2 {
			if got := readOriginals(t, s, 1); !slices.Equal(got, want) {
				t.Errorf("%q, want %q", got, want)
			}
		}
	})
}

// Without the setting there is nothing to do; a folder that is not there keeps
// what is known.
func TestScanNoBackup(t *testing.T) {
	bare, _ := fresh(t)
	if _, err := bare.ScanOriginals(context.Background()); !errors.Is(err, books.ErrNoBackup) {
		t.Errorf("scan: %v", err)
	}
	if _, err := bare.Originals(); !errors.Is(err, books.ErrNoBackup) {
		t.Errorf("read: %v", err)
	}

	s, _, backup := originalsOf(t)
	write(t, filepath.Join(backup, "notes.txt"), "x")
	readOriginals(t, s, 1)
	if err := os.RemoveAll(backup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScanOriginals(context.Background()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if found, err := s.Originals(); err != nil || !strings.HasPrefix(toldMatches(found)[0], "notes.txt") {
		t.Errorf("forgotten: %+v, %v", found, err)
	}
}

// A backup that lost all that is known at once is not mounted, or another disk:
// the catalogue stays. What Kontor retired may be gone.
func TestScanEmptied(t *testing.T) {
	folders, d := testkit.Folders(t), testkit.Database(t)
	folders[model.RootBackup] = t.TempDir()
	s := siteOf(libraryOn(d, novels, folders))
	s.UseOriginals(repos.NewOriginals(d), folders)
	backup, changes := folders[model.RootBackup], repos.NewChanges(d).Of(novels)
	for _, name := range []string{"Fog.txt", "Sea.txt"} {
		write(t, filepath.Join(backup, name), "x")
	}
	readOriginals(t, s, 2)

	// refused scans, and says how many originals are still known.
	refused := func(what string) {
		t.Helper()
		_, err := s.ScanOriginals(context.Background())
		found, readErr := s.Originals()
		if !errors.Is(err, errNoneLeft) || readErr != nil || len(found) != 2 {
			t.Errorf("%s: %v, %d known, %v", what, err, len(found), readErr)
		}
	}
	retired := func(name string, state model.ChangeState) {
		t.Helper()
		change, err := plan.Retire(name, []plan.Held{{Sum: "s"}}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		change.State = state
		if _, err := changes.Add(change); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(backup, name)); err != nil {
			t.Fatal(err)
		}
	}

	// A shelve of the inbox is no retiring, however its folder is called.
	if _, err := changes.Add(model.Change{Kind: model.ChangeShelve, Folder: "Krimis/Sea.txt", State: model.StateApplied}); err != nil {
		t.Fatal(err)
	}
	retired("Fog.txt", model.StateApplied)
	retired("Sea.txt", model.StateUndone) // taken back, so it should be there
	refused("empty")
	write(t, filepath.Join(backup, "other.txt"), "x")
	refused("another disk")

	retired("Sea.txt", model.StateApplied)
	if got := readOriginals(t, s, 1); !slices.Equal(got, []string{"other.txt none noaudio"}) {
		t.Errorf("after all were retired: %q", got)
	}
}
