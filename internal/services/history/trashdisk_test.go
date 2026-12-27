package history_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
)

const (
	ownDrive   = 1
	mountPoint = 2 // what is left where the drive is not mounted
)

// drives is a world with one deletion in its trash, counted when asked.
type drives struct {
	world
	first model.Change
}

func newDrives(t *testing.T) drives {
	t.Helper()
	w := newWorld(t)
	w.history.UseCounts(jobs.New()) // never served
	w.history.FakeDisk(ownDrive)
	return drives{world: w, first: w.deletion(t)}
}

// bin counts and returns what the page then says of the trash.
func (d drives) bin(t *testing.T) history.TrashBin {
	t.Helper()
	if err := d.history.Count(t.Context()); err != nil {
		t.Fatal(err)
	}
	return d.trash(t, history.TrashFilter{}).Bins[0]
}

// takeOut moves what lies in the trash aside and returns how to put it back.
func (d drives) takeOut(t *testing.T) (back func()) {
	t.Helper()
	at := filepath.Join(d.folders[model.RootTrash], "now-inbox")
	aside := filepath.Join(t.TempDir(), "aside")
	if err := os.Rename(at, aside); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(aside, at); err != nil {
			t.Fatal(err)
		}
	}
}

func quiet(t *testing.T, when string, bin history.TrashBin) {
	t.Helper()
	if bin.Empty || bin.Gone {
		t.Errorf("%s: empty %v, gone %v", when, bin.Empty, bin.Gone)
	}
}

// Emptied by hand on the same device is no missing drive, at once or later.
func TestTrashEmptiedSameDisk(t *testing.T) {
	d := newDrives(t)
	d.bin(t)
	d.takeOut(t)
	quiet(t, "emptied", d.bin(t))
	put(t, d.folders[model.RootTrash], "new", "x")
	quiet(t, "then something new", d.bin(t))
}

// On another device the drive is missing, also once Kontor wrote there.
func TestTrashOtherDisk(t *testing.T) {
	d := newDrives(t)
	d.bin(t)
	back := d.takeOut(t)
	d.history.FakeDisk(mountPoint)
	if bin := d.bin(t); !bin.Empty {
		t.Errorf("unmounted: %+v", bin)
	}
	put(t, d.folders[model.RootTrash], "new", "x")
	for range 2 {
		if bin := d.bin(t); !bin.Gone {
			t.Errorf("written to: %+v", bin)
		}
	}
	back()
	d.history.FakeDisk(ownDrive)
	quiet(t, "mounted again", d.bin(t))
}

// After a restart the device of before is not known: an empty trash warns until
// something is found there.
func TestTrashFirstCount(t *testing.T) {
	d := newDrives(t)
	d.takeOut(t)
	for range 2 {
		if bin := d.bin(t); !bin.Empty {
			t.Errorf("first: %+v", bin)
		}
	}
	put(t, d.folders[model.RootTrash], "new", "x")
	quiet(t, "something new", d.bin(t))
}

// Started without the drive, Kontor takes what lies in the mount point for the
// trash; once the drive is there its own files tell.
func TestTrashDriveComesLater(t *testing.T) {
	d := newDrives(t)
	back := d.takeOut(t)
	d.history.FakeDisk(mountPoint)
	put(t, d.folders[model.RootTrash], "stray", "x")
	d.bin(t)

	if err := os.Remove(filepath.Join(d.folders[model.RootTrash], "stray")); err != nil {
		t.Fatal(err)
	}
	back()
	d.history.FakeDisk(ownDrive)
	quiet(t, "mounted", d.bin(t))
}

// The same, where the drive holds nothing but loose files.
func TestTrashLooseDriveLater(t *testing.T) {
	d := newDrives(t)
	d.takeOut(t)
	d.history.FakeDisk(mountPoint)
	put(t, d.folders[model.RootTrash], "stray", "x")
	d.bin(t)

	if err := os.Remove(filepath.Join(d.folders[model.RootTrash], "stray")); err != nil {
		t.Fatal(err)
	}
	put(t, d.folders[model.RootTrash], "old", "x")
	d.history.FakeDisk(ownDrive)
	quiet(t, "mounted", d.bin(t))
}

// What Kontor puts into the mount point of a missing drive does not pass for it.
func TestTrashChangeWithoutDrive(t *testing.T) {
	d := newDrives(t)
	d.bin(t)
	d.takeOut(t)
	d.history.FakeDisk(mountPoint)
	d.deletionTo(t, "later-inbox/fog")
	for range 3 {
		if bin := d.bin(t); !bin.Gone {
			t.Errorf("%+v", bin)
		}
	}
}

// The files of a change that began during the walk are its own, not loose.
func TestTrashChangeDuringCount(t *testing.T) {
	d := newDrives(t)
	put(t, d.folders[model.RootTrash], "mine", "x")
	came := false
	during := cutAfter{t.Context(), func() bool {
		if !came {
			came = true
			d.deletionTo(t, "later-inbox/fog")
		}
		return false
	}}
	if err := d.history.Count(during); err != nil {
		t.Fatal(err)
	}
	if got := d.trash(t, history.TrashFilter{}).Bins[0].Loose.Files; got != 1 {
		t.Errorf("%d loose", got)
	}
}
