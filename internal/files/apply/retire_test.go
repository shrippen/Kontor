package apply_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// backupFolders are the music folders with one of originals, each with a file
// x, and one of joined books.
func backupFolders(t *testing.T) files.Folders {
	t.Helper()
	folders := testkit.Folders(t)
	folders[model.RootBackup], folders[model.RootWork] = t.TempDir(), t.TempDir()
	for root, dir := range folders {
		testkit.Audio(t, filepath.Join(dir, "x.flac"), model.Tags{"TITLE": {string(root)}})
	}
	return folders
}

func treesOf(t *testing.T, folders files.Folders) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range folders {
		maps.Copy(out, testkit.Tree(t, dir))
	}
	return out
}

// Of backup a file only goes to the trash and comes back from there. Every
// other step from or to it is refused, and nothing changes.
func TestBackupOnlyRetired(t *testing.T) {
	folders := backupFolders(t)
	w := apply.New(folders, apply.Writable)
	backup, fresh := place(model.RootBackup, "x.flac"), place(model.RootBackup, "new/y.flac")

	steps := map[string]model.Step{
		"copy out":            {Kind: model.StepCopy, From: backup, To: place(model.RootLibrary, "y.flac")},
		"copy to the trash":   {Kind: model.StepCopy, From: backup, To: place(model.RootTrash, "y.flac")},
		"copy in":             {Kind: model.StepCopy, From: place(model.RootLibrary, "x.flac"), To: fresh},
		"copy from the trash": {Kind: model.StepCopy, From: place(model.RootTrash, "x.flac"), To: fresh},
		"tags":                {Kind: model.StepCopy, From: backup, To: fresh, After: model.Tags{"TITLE": {"new"}}},
		"picture":             {Kind: model.StepCopy, From: backup, To: fresh, Images: model.ImagesDrop},
		"text file":           {Kind: model.StepWrite, From: fresh, To: fresh, FromSum: model.ContentSum("x"), Content: "x"},
		"text over":           {Kind: model.StepWrite, From: backup, To: backup, FromSum: model.ContentSum("x"), Content: "x"},
		"within":              {Kind: model.StepMove, From: backup, To: fresh},
	}
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootWork} {
		steps["to "+string(root)] = model.Step{Kind: model.StepMove, From: backup, To: place(root, "y.flac")}
		steps["from "+string(root)] = model.Step{Kind: model.StepMove, From: place(root, "x.flac"), To: fresh}
	}

	before := treesOf(t, folders)
	for name, step := range steps {
		if status, err := w.Status(step); err == nil {
			t.Errorf("%s: status %q", name, status)
		}
		if err := w.Do(step); err == nil {
			t.Errorf("%s: done", name)
		}
		if err := w.Clean(step); err == nil {
			t.Errorf("%s: cleaned", name)
		}
	}
	if after := treesOf(t, folders); !maps.Equal(before, after) {
		t.Errorf("changed: %v", after)
	}

	sum, err := w.Sum(backup)
	if err != nil {
		t.Fatal(err)
	}
	out := model.Step{Kind: model.StepMove, From: backup, To: place(model.RootTrash, "y.flac"), FromSum: sum}
	back := model.Step{Kind: model.StepMove, From: out.To, To: backup, FromSum: sum}
	if err := errors.Join(w.Do(out), w.Do(back)); err != nil {
		t.Errorf("to the trash and back: %v", err)
	}
}

// Without the setting there is no such folder. With it, one that is not there
// stops nothing else, and nothing makes it.
func TestBackupMissing(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootTrash], "x.flac"), nil)
	step := model.Step{Kind: model.StepMove, From: place(model.RootTrash, "x.flac"), To: place(model.RootBackup, "Fog/x.flac")}
	if err := apply.New(folders, apply.Writable).Do(step); !errors.Is(err, files.ErrOutside) {
		t.Errorf("not configured: %v", err)
	}

	folders[model.RootBackup] = filepath.Join(t.TempDir(), "backup")
	w := apply.New(folders, apply.Writable)
	unlock, err := w.Lock()
	if err != nil {
		t.Fatalf("missing: %v", err)
	}
	unlock()
	if err := w.Do(step); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := os.Stat(folders[model.RootBackup]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("made: %v", err)
	}
}

// A link does not go to the trash, and nothing outside backup is reached
// through one.
func TestBackupLinks(t *testing.T) {
	folders := backupFolders(t)
	w := apply.New(folders, apply.Writable)
	dir := folders[model.RootBackup]
	for name, target := range map[string]string{"in.flac": "x.flac", "out.flac": filepath.Join(folders[model.RootLibrary], "x.flac"), "library": folders[model.RootLibrary]} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	before := treesOf(t, files.Folders{model.RootLibrary: folders[model.RootLibrary]})
	for name, want := range map[string]error{"in.flac": apply.ErrLink, "out.flac": files.ErrOutside, "library/x.flac": files.ErrOutside, "../x.flac": files.ErrOutside} {
		step := model.Step{Kind: model.StepMove, From: place(model.RootBackup, name), To: place(model.RootTrash, "y.flac")}
		if _, err := w.Status(step); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	if after := treesOf(t, files.Folders{model.RootLibrary: folders[model.RootLibrary]}); !maps.Equal(before, after) {
		t.Errorf("library: %v", after)
	}
}
