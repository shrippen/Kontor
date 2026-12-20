package apply_test

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

func place(root model.Root, rel string) model.Place { return model.Place{Root: root, Rel: rel} }

func copyStep() model.Step {
	return model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "a/track 1.flac"), To: place(model.RootLibrary, "X/Y/1.flac"),
		After: model.Tags{"TITLE": {"new"}}}
}

func TestReadOnlyWritesNothing(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	base := filepath.Dir(folders[model.RootInbox])
	before := testkit.Tree(t, base)

	w := apply.New(folders, apply.ReadOnly)
	if err := w.Do(copyStep()); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("do: %v", err)
	}
	if _, err := w.Lock(); !errors.Is(err, apply.ErrReadOnly) {
		t.Errorf("lock: %v", err)
	}
	if after := testkit.Tree(t, base); !maps.Equal(before, after) {
		t.Error("files changed")
	}
}

func TestNeverOverwrites(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	there := filepath.Join(folders[model.RootLibrary], "X/Y/1.flac")
	testkit.Audio(t, there, model.Tags{"TITLE": {"mine"}})
	before := testkit.Tree(t, filepath.Dir(there))[there]

	w := apply.New(folders, apply.Writable)
	for _, kind := range []model.StepKind{model.StepCopy, model.StepMove} {
		step := copyStep()
		step.Kind = kind
		if err := w.Do(step); !errors.Is(err, apply.ErrExists) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if after := testkit.Tree(t, filepath.Dir(there))[there]; after != before {
		t.Error("the file there changed")
	}
}

func TestStaysInside(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	if err := os.Symlink(t.TempDir(), filepath.Join(folders[model.RootLibrary], "link")); err != nil {
		t.Fatal(err)
	}

	w := apply.New(folders, apply.Writable)
	for _, rel := range []string{"../out.flac", "/etc/out.flac", "link/out.flac", "link/new/out.flac"} {
		step := copyStep()
		step.To.Rel = rel
		if err := w.Do(step); !errors.Is(err, files.ErrOutside) {
			t.Errorf("%s: %v", rel, err)
		}
	}
}

// wma cannot hold every tag. Such a file is refused, not filed half tagged.
const wma = ".wma"

// Every format must give back exactly what was written, also several values
// and names only Kontor uses.
func TestTagsInEveryFormat(t *testing.T) {
	after := model.Tags{"TITLE": {"Ünï 曲"}, "ARTISTS": {"One", "Two"}, "TRACKNUMBER": {"3"}, "TRACKTOTAL": {"12"}, "DISCNUMBER": {"2"},
		"DATE": {"2018-05-04"}, "COMPILATION": {"1"}, "MUSICBRAINZ_ALBUMID": {"id"}, "RELEASECOUNTRY": {"JP"},
		"RELEASETYPE": {"album", "soundtrack"}, "MUSICBRAINZ_ALBUMCOMMENT": {"c"}, "COMMENT": nil}

	for _, ext := range testkit.Formats {
		folders := testkit.Folders(t)
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], "x"+ext), model.Tags{"TITLE": {"old"}, "COMMENT": {"gone"}, "OWN": {"stays"}})

		to := filepath.Join(folders[model.RootLibrary], "x"+ext)
		step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), After: after}
		w := apply.New(folders, apply.Writable)
		err := w.Do(step)
		if ext == wma {
			if _, statErr := os.Stat(to); !errors.Is(err, apply.ErrVerify) || statErr == nil {
				t.Errorf("%s: %v", ext, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if status, err := w.Status(step); status != apply.After || err != nil {
			t.Errorf("%s: %s %v", ext, status, err)
		}
		got, err := scan.Tags(to)
		if err != nil || (ext != ".m4a" && !reflect.DeepEqual(got["OWN"], []string{"stays"})) {
			t.Errorf("%s: own tag lost: %v %v", ext, got, err)
		}
	}
}

// TagLib turns "title" into "TITLE": not what was asked for, so nothing may
// land.
func TestWrongTagsNeverLand(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	step := copyStep()
	step.After = model.Tags{"title": {"new"}}
	if err := apply.New(folders, apply.Writable).Do(step); !errors.Is(err, apply.ErrVerify) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "X/Y/1.flac")); err == nil {
		t.Error("the file is there")
	}
}

const limitEnv = "KONTOR_TEST_LIMIT"

// The disk fills up while TagLib makes room for the tags. It does not say
// so and the tags read back fine, but the sound is cut short. A limit on
// the file size gives the same failed write; it counts for the whole
// process, so the test calls itself.
func TestFullDiskIsNoticed(t *testing.T) {
	if ext := os.Getenv(limitEnv); ext != "" {
		writeWithLimit(t, ext)
		return
	}
	for _, ext := range testkit.Formats {
		cmd := exec.Command(os.Args[0], "-test.run=TestFullDiskIsNoticed")
		cmd.Env = append(os.Environ(), limitEnv+"="+ext)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", ext, err, out)
		}
	}
}

func writeWithLimit(t *testing.T, ext string) {
	signal.Ignore(syscall.SIGXFSZ)
	folders := testkit.Folders(t)
	from := filepath.Join(folders[model.RootInbox], "x"+ext)
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}})
	info, err := os.Stat(from)
	if err != nil {
		t.Fatal(err)
	}

	tags := model.Tags{"LYRICS": {strings.Repeat("la ", 40_000)}}
	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x"+ext), To: place(model.RootLibrary, "x"+ext), After: tags}
	limit := uint64(info.Size()) + uint64(len(tags["LYRICS"][0])) - 1000
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: limit, Max: limit}); err != nil {
		t.Fatal(err)
	}
	if err := apply.New(folders, apply.Writable).Do(step); err == nil {
		t.Error("a file cut short counts as done")
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "x"+ext)); err == nil {
		t.Error("the file is in the library")
	}
}

func TestLockChecksFolders(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootInbox] += "-gone"
	if _, err := apply.New(folders, apply.Writable).Lock(); !errors.Is(err, apply.ErrFolder) {
		t.Errorf("no inbox: %v", err)
	}

	// Undo needs a rename from the library to the trash.
	other, err := os.MkdirTemp("/dev/shm", "kontor-test-")
	if err != nil {
		t.Skip("no second file system")
	}
	defer os.RemoveAll(other)
	folders = testkit.Folders(t)
	folders[model.RootTrash] = other
	if _, err := apply.New(folders, apply.Writable).Lock(); !errors.Is(err, syscall.EXDEV) {
		t.Errorf("trash on another disk: %v", err)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); len(got) != 1 {
		t.Errorf("the probe stays behind: %v", got)
	}
}

func TestStatus(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "a", ".flac", 1)
	w := apply.New(folders, apply.Writable)

	step := copyStep()
	sum, err := w.Sum(step.From)
	if err != nil {
		t.Fatal(err)
	}
	step.FromSum = sum
	expect := func(name string, want apply.Status) {
		t.Helper()
		if status, err := w.Status(step); status != want || err != nil {
			t.Errorf("%s: %s %v", name, status, err)
		}
	}

	expect("planned", apply.Before)
	step.FromSum = "other"
	expect("other source", apply.Lost)
	step.From.Rel = "a/none.flac"
	expect("no source", apply.Lost)

	step = copyStep()
	if err := w.Do(step); err != nil {
		t.Fatal(err)
	}
	expect("done, hash not logged", apply.After)
	step.ToSum = "other"
	expect("changed since", apply.Foreign)

	// The right tags, but another sound: not from this step.
	step.ToSum = ""
	to := filepath.Join(folders[model.RootLibrary], step.To.Rel)
	data, err := os.ReadFile(to)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 0xff
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
	expect("other sound", apply.Foreign)

	// A move with both ends there has not happened, and must not.
	move := model.Step{Kind: model.StepMove, From: step.To, To: copyStep().From}
	if move.FromSum, err = w.Sum(move.To); err != nil {
		t.Fatal(err)
	}
	step = move
	expect("both ends", apply.Foreign)
}
