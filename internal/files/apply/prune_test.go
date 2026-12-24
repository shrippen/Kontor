package apply_test

import (
	"bytes"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// leaving are changes that leave a folder empty, in the inbox or the library.
func leaving() map[string]func(w crossWorld) model.Change {
	out := maps.Clone(crossKinds)
	out["replace"] = func(w crossWorld) model.Change {
		old := w.track(place(model.RootLibrary, "Old/CD1/1.flac"))
		wish := w.track(place(model.RootInbox, crossInbox+"/1.flac"))
		wish.Path = crossFolder + "/1.flac"
		planned, err := plan.Import("Fog", []plan.Wish{wish}, nil, nil, model.ImagesKeep)
		w.must(err)
		return w.preview(plan.Replace(plan.Clear(planned, crossInbox, oldTime), "Old", []plan.Held{{Name: "CD1/1.flac", Sum: old.Sum}}, oldTime))
	}
	out["move"] = func(w crossWorld) model.Change {
		one, two := w.track(place(model.RootLibrary, "Ann/a/1.flac")), w.track(place(model.RootLibrary, "Ann/a/CD2/2.flac"))
		return w.preview(plan.Move(plan.Relocation{Title: "Fog", From: "Ann/a", To: "Bob/a", Held: []plan.Held{{Name: "1.flac", Sum: one.Sum}, {Name: "CD2/2.flac", Sum: two.Sum}}}))
	}
	out["text"] = func(w crossWorld) model.Change {
		return w.text("Ann/Fog/desc.txt", oldTime)
	}
	return out
}

// text plans to save a description anew, as the maintenance page does.
func (w crossWorld) text(file string, now time.Time) model.Change {
	at := place(model.RootLibrary, file)
	w.must(errors.Join(os.MkdirAll(filepath.Dir(w.path(at)), 0o755), os.WriteFile(w.path(at), []byte("K\xe4se"), 0o644)))
	sum, err := scan.SumAt(w.folders, at)
	w.must(err)
	return w.preview(plan.Rewrite("Fog", file, sum, "Käse", now), nil)
}

// kept are the files of inbox and library, without the folders.
func (w crossWorld) kept() map[string]string {
	out := w.files()
	maps.DeleteFunc(out, func(_, sum string) bool { return sum == "folder" })
	return out
}

// stuck is a writer on a disk that lets no folder be removed.
func (w crossWorld) stuck(errno error, trips ...trip) *apply.Writer {
	writer, _ := w.writer(trips...)
	writer.HookRmdir(func(string) error { return errno })
	return writer
}

// A folder that cannot be removed is no reason to fail: a mount point, or one
// in a folder Kontor may not write in. It stays, empty; the change is done, can
// be taken back, and done again.
func TestFolderStays(t *testing.T) {
	for _, errno := range []error{unix.EACCES, unix.EPERM, unix.EBUSY, unix.EROFS} {
		for kind, planned := range leaving() {
			t.Run(errno.Error()+"/"+kind, func(t *testing.T) {
				t.Parallel()
				w := newCross(t, played)
				first := planned(w)
				before := w.kept()
				service := w.serviceOf(w.stuck(errno))
				w.must(service.Apply(first.ID))
				after := slices.Sorted(maps.Keys(w.kept()))
				if _, err := service.Undo(first.ID); err != nil {
					t.Fatal(err)
				}
				if got := w.kept(); !maps.Equal(got, before) || w.state(first.ID) != model.StateUndone {
					t.Errorf("after undo: %s %v", w.state(first.ID), got)
				}

				again := first
				again.ID = 0
				again, err := service.Preview(again, model.OriginOwner)
				w.must(err)
				w.must(service.Apply(again.ID))
				if got := slices.Sorted(maps.Keys(w.kept())); !slices.Equal(got, after) {
					t.Errorf("done again: %v", got)
				}
				w.tidy("done again")
			})
		}
	}
}

// Whatever goes wrong beside it, the change is taken back or finished.
func TestFolderStaysEveryMishap(t *testing.T) {
	for kind, planned := range leaving() {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			everyTrip(0, []how{failBefore, failHalf, failAfter, crashBefore, crashHalf, crashAfter}, func(at trip) bool {
				w := newCross(t, played)
				first := planned(w)
				before := w.kept()
				writer, tripping := w.writer(at)
				writer.HookRmdir(func(string) error { return unix.EACCES })
				died := dies(func() { _ = w.serviceOf(writer).Apply(first.ID) })
				if died {
					w.must(w.serviceOf(w.stuck(unix.EACCES)).Repair())
				}
				got, state := w.kept(), w.state(first.ID)
				if state.Open() || state == model.StateFailed && !maps.Equal(got, before) {
					t.Errorf("%+v: %s %v", at, state, got)
				}
				w.tidy(kind)
				return tripping.done > 0
			})
		})
	}
}

// What else the disk says is an error still.
func TestFolderErrors(t *testing.T) {
	w := newCross(t, played)
	first := leaving()["edit"](w)
	if err := w.serviceOf(w.stuck(unix.EIO)).Apply(first.ID); !errors.Is(err, unix.EIO) {
		t.Errorf("%v", err)
	}
}

// Without the right to write in the folder above, rmdir says "permission
// denied" even of a folder that is not empty.
func TestFolderAboveShut(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write everywhere")
	}
	w := newCross(t, single)
	first := leaving()["replace"](w)
	other := w.track(place(model.RootLibrary, "Shut/a/1.flac"))
	w.track(place(model.RootLibrary, "Shut/a/2.flac"))
	text := w.text("Shut/b/desc.txt", oldTime)
	for _, dir := range []string{"Old", "Shut"} {
		above := w.path(place(model.RootLibrary, dir))
		w.must(os.Chmod(above, 0o555))
		t.Cleanup(func() { _ = os.Chmod(above, 0o755) })
	}
	var log bytes.Buffer
	usual := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(usual)

	before := w.kept()
	w.must(w.service().Apply(first.ID))
	if _, err := os.Stat(w.path(place(model.RootLibrary, "Old/CD1"))); err != nil {
		t.Errorf("not the case meant: %v", err)
	}
	if _, err := w.service().Undo(first.ID); err != nil {
		t.Fatal(err)
	}
	edit := w.preview(plan.Edit("Fog", "Shut/a", []plan.Wish{other}, oldTime.Add(time.Hour)))
	for _, planned := range []model.Change{edit, text} {
		w.must(w.service().Apply(planned.ID))
		if _, err := w.service().Undo(planned.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.kept(); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
	const stays = "an empty folder stays"
	if said := log.String(); !strings.Contains(said, stays+", it cannot be removed\" folder="+w.path(place(model.RootLibrary, "Old/CD1"))) || strings.Contains(said, "Shut/a") {
		t.Errorf("said of the wrong folders:\n%s", said)
	}
}

// An empty folder that stayed is free, for an import too; one with any file,
// hidden or half written, and a link are not.
func TestFreeFolder(t *testing.T) {
	for name, want := range map[string]error{"": nil, "CD1/x.txt": change.ErrTaken, ".hidden": change.ErrTaken, model.OwnPrefix + "x": change.ErrTaken, "link": change.ErrTaken} {
		w := newCross(t, single)
		wish := w.track(place(model.RootInbox, crossInbox+"/1.flac"))
		wish.Path = crossFolder + "/1.flac"
		planned, err := plan.Import("Fog", []plan.Wish{wish}, nil, nil, model.ImagesKeep)
		w.must(err)
		folder := w.path(place(model.RootLibrary, crossFolder))
		w.must(os.MkdirAll(filepath.Join(folder, "CD1"), 0o755))
		switch {
		case name == "link":
			w.must(errors.Join(os.Rename(folder, folder+" 2"), os.Symlink(folder+" 2", folder)))
		case name != "":
			w.must(os.WriteFile(filepath.Join(folder, name), nil, 0o644))
		}
		if _, err := w.service().Preview(planned, model.OriginOwner); !errors.Is(err, want) {
			t.Errorf("%q: %v", name, err)
		}
	}
}
