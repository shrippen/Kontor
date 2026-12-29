package apply_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/rsync"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// These tests move files to a trash on another file system, below the
// changes that do so. Where there is no second file system or no rsync,
// one is played: renames between the folders give EXDEV, Go copies.

const (
	crossInbox  = "auto/New"
	crossFolder = "Ann/Fog"
)

// oldTime tells whether a move keeps the time of a file.
var oldTime = time.Date(2003, 4, 5, 6, 7, 8, 9000, time.UTC)

// how is what happens at one operation on the disk.
type how int

const (
	failBefore  how = iota // nothing is done, and an error comes back
	failAfter              // it is done, and an error comes back all the same
	failHalf               // half a copy is there, and an error comes back
	crashBefore            // the program dies before it
	crashAfter             // the program dies after it
	crashHalf              // the program dies with half a copy there
)

// trip is one mishap: at which operation, from 0, and what happens.
type trip struct {
	at  int
	how how
}

// tripper counts the operations and lets those of its trips go wrong.
type tripper struct {
	trips []trip
	count int
	done  int // how many trips came to pass
}

func (r *tripper) around(kind, path string, do func() error) error {
	// The probe is written anew each time and moves no music.
	if filepath.Base(path) == model.OwnPrefix+"probe" {
		return do()
	}
	now := r.count
	r.count++
	if r.done >= len(r.trips) || r.trips[r.done].at != now {
		return do()
	}
	way := r.trips[r.done].how
	r.done++

	if kind == "copy" && (way == failHalf || way == crashHalf) {
		if err := os.WriteFile(path, []byte("half"), 0o644); err != nil {
			return err
		}
	}
	if way == failAfter || way == crashAfter {
		if err := do(); err != nil {
			return err
		}
	}
	if way >= crashBefore {
		panic(testkit.Crash)
	}
	return testkit.ErrFail
}

// smooth lets nothing go wrong.
func smooth(_, _ string, do func() error) error { return do() }

// goCopy stands in for rsync.
func goCopy(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return errors.Join(os.WriteFile(to, data, 0o600), os.Chmod(to, info.Mode()), os.Chtimes(to, info.ModTime(), info.ModTime()))
}

// disks is a kind of file system boundary.
type disks struct {
	name  string
	copy  func(from, to string) error
	trash func(t *testing.T, folders files.Folders)
	apart func(folders files.Folders) func(a, b string) bool
}

// farFolder is a folder of the library on a file system of its own, where one is
// played.
const farFolder = "Far"

// played is a boundary around the trash and farFolder that any machine has.
var played = disks{
	name:  "played",
	copy:  goCopy,
	trash: func(*testing.T, files.Folders) {},
	apart: func(folders files.Folders) func(a, b string) bool {
		beyond := func(path string) bool {
			return strings.HasPrefix(path, folders[model.RootTrash]+"/") || strings.HasPrefix(path, filepath.Join(folders[model.RootLibrary], farFolder)+"/")
		}
		return func(a, b string) bool { return beyond(a) != beyond(b) }
	},
}

// single is no boundary at all: there a move is one rename.
var single = disks{
	name:  "single",
	copy:  goCopy,
	trash: func(*testing.T, files.Folders) {},
	apart: func(files.Folders) func(a, b string) bool { return func(a, b string) bool { return false } },
}

// boundaries are the kinds this machine has; the played one always runs.
func boundaries(t *testing.T) []disks {
	t.Helper()
	client, err := rsync.New(rsync.Program)
	if err != nil {
		t.Logf("only a played boundary: %v", err)
		return []disks{played}
	}
	here, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	there, err := os.Stat("/dev/shm")
	if err != nil || here.Sys().(*syscall.Stat_t).Dev == there.Sys().(*syscall.Stat_t).Dev {
		t.Log("only a played boundary: no second file system")
		return []disks{played}
	}

	return []disks{played, {
		name: "real",
		copy: func(from, to string) error { return client.Copy(context.Background(), from, to) },
		trash: func(t *testing.T, folders files.Folders) {
			dir, err := os.MkdirTemp("/dev/shm", "kontor-test-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			folders[model.RootTrash] = dir
		},
		apart: func(files.Folders) func(a, b string) bool { return func(a, b string) bool { return false } },
	}}
}

// crossWorld is folders with the trash on another file system.
type crossWorld struct {
	t       *testing.T
	disks   disks
	folders files.Folders
	db      *sql.DB
}

func newCross(t *testing.T, on disks) crossWorld {
	t.Helper()
	w := crossWorld{t: t, disks: on, folders: testkit.Folders(t), db: testkit.Database(t)}
	w.folders[model.RootBackup] = t.TempDir()
	on.trash(t, w.folders)
	w.must((change.Libraries{model.MusicLibrary: w.service()}).Adopt(model.MusicLibrary))
	return w
}

func (w crossWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w crossWorld) writer(trips ...trip) (*apply.Writer, *tripper) {
	writer, tripping := apply.New(w.folders, apply.Writable), &tripper{trips: trips}
	writer.UseCopy(w.disks.copy)
	writer.Hook(w.disks.apart(w.folders), tripping.around)
	return writer, tripping
}

func (w crossWorld) serviceOf(writer *apply.Writer) *change.Service {
	return change.New(repos.NewChanges(w.db), repos.NewMark(w.db), writer, w.folders)
}

func (w crossWorld) service() *change.Service {
	writer, _ := w.writer()
	return w.serviceOf(writer)
}

func (w crossWorld) path(at model.Place) string { return filepath.Join(w.folders[at.Root], at.Rel) }

func (w crossWorld) track(at model.Place) plan.Wish {
	w.t.Helper()
	testkit.Audio(w.t, w.path(at), model.Tags{"ALBUM": {"old"}, "TITLE": {at.Rel}})
	w.must(errors.Join(os.Chtimes(w.path(at), oldTime, oldTime), os.Chmod(w.path(at), 0o640)))
	sum, err := scan.SumAt(w.folders, at)
	w.must(err)
	return plan.Wish{Track: model.Track{Place: at}, Sum: sum, Tags: model.Tags{"ALBUM": {"Fog"}}}
}

func (w crossWorld) preview(planned model.Change, err error) model.Change {
	w.t.Helper()
	w.must(err)
	planned, err = w.service().Preview(planned, model.OriginOwner)
	w.must(err)
	return planned
}

// longName has 250 bytes; a file system allows 255.
var longName = strings.Repeat("ü", 122) + "x.flac"

// retired is the change that puts the entry of backup with this one file in the
// trash; name is that of the file below the entry, "" for a loose one.
func (w crossWorld) retired(entry, name string) model.Change {
	wish := w.track(place(model.RootBackup, filepath.Join(entry, name)))
	return w.preview(plan.Retire(entry, []plan.Held{{Name: name, Sum: wish.Sum}}, oldTime))
}

// crossKinds are changes that move files over the boundary: an import takes
// the originals from the inbox to the trash, an edit those of the library,
// and puts a file in their place, a retirement those of backup. A move stays
// in the library.
var crossKinds = map[string]func(w crossWorld) model.Change{
	"retire":       func(w crossWorld) model.Change { return w.retired("Fog", "CD1/1.flac") },
	"retire loose": func(w crossWorld) model.Change { return w.retired("Fog.flac", "") },
	"import": func(w crossWorld) model.Change {
		wish := w.track(place(model.RootInbox, crossInbox+"/-a:b ü\n.flac"))
		wish.Path = crossFolder + "/1.flac"
		planned, err := plan.Import("Fog", []plan.Wish{wish}, nil, nil, model.ImagesKeep)
		return w.preview(plan.Clear(planned, crossInbox, oldTime), err)
	},
	"long names": func(w crossWorld) model.Change {
		wish := w.track(place(model.RootInbox, crossInbox+"/"+longName))
		wish.Path = crossFolder + "/" + longName
		planned, err := plan.Import("Fog", []plan.Wish{wish}, nil, nil, model.ImagesKeep)
		return w.preview(plan.Clear(planned, crossInbox, oldTime), err)
	},
	"long name to the trash": func(w crossWorld) model.Change {
		wish := w.track(place(model.RootInbox, crossInbox+"/"+longName))
		return w.preview(plan.Shelve(crossInbox, []plan.Held{{Name: longName, Sum: wish.Sum}}, plan.InTrash(crossInbox, oldTime)))
	},
	"edit": func(w crossWorld) model.Change {
		wish := w.track(place(model.RootLibrary, crossFolder+"/1.flac"))
		return w.preview(plan.Edit("Fog", crossFolder, []plan.Wish{wish}, oldTime))
	},
	"move": func(w crossWorld) model.Change {
		wish := w.track(place(model.RootLibrary, crossFolder+"/CD1/1.flac"))
		return w.preview(plan.Move(plan.Relocation{Title: "Fog", From: crossFolder, To: farFolder + "/Fog", Held: []plan.Held{{Name: "CD1/1.flac", Sum: wish.Sum}}}))
	},
}

// lastingMark is the file backup keeps from the first retirement on.
const lastingMark = model.OwnPrefix + "backup"

// files lists what is in inbox, library and backup, with time and rights,
// without the lasting mark of backup.
func (w crossWorld) files() map[string]string {
	w.t.Helper()
	out := map[string]string{}
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootBackup} {
		for path, sum := range testkit.Tree(w.t, w.folders[root]) {
			info, err := os.Lstat(path)
			w.must(err)
			out[path] = sum
			if !info.IsDir() {
				out[path] += fmt.Sprint(info.ModTime().UTC(), info.Mode())
			}
		}
	}
	delete(out, filepath.Join(w.folders[model.RootBackup], lastingMark))
	return out
}

// tidy makes sure nothing of Kontor's own is left but marks and lock.
func (w crossWorld) tidy(what string) {
	w.t.Helper()
	for _, dir := range w.folders {
		w.must(filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			own := strings.HasPrefix(entry.Name(), model.OwnPrefix) && entry.Name() != scan.MarkName && entry.Name() != scan.InboxMarkName
			if own && path != filepath.Join(w.folders[model.RootBackup], lastingMark) {
				w.t.Errorf("%s: %s is left", what, path)
			}
			return err
		}))
	}
}

// holds makes sure a file with this content is somewhere.
func (w crossWorld) holds(what, sum string) {
	w.t.Helper()
	for _, dir := range w.folders {
		for _, got := range testkit.Tree(w.t, dir) {
			if got == sum {
				return
			}
		}
	}
	w.t.Errorf("%s: the original is lost", what)
}

func (w crossWorld) state(id int64) model.ChangeState {
	w.t.Helper()
	found, err := w.service().Get(id)
	w.must(err)
	return found.State
}

// dies runs fn and says whether the program died in it.
func dies(fn func()) (died bool) {
	defer func() {
		if got := recover(); got != nil {
			if got != testkit.Crash {
				panic(got)
			}
			died = true
		}
	}()
	fn()
	return false
}

func forCross(t *testing.T, run func(t *testing.T, on disks, planned func(w crossWorld) model.Change)) {
	t.Helper()
	for _, on := range append(boundaries(t), single) {
		for kind, planned := range crossKinds {
			t.Run(on.name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				run(t, on, planned)
			})
		}
	}
}

// The change and its undo give back the same files, with time and rights.
func TestCrossAndUndo(t *testing.T) {
	forCross(t, func(t *testing.T, on disks, plannedBy func(w crossWorld) model.Change) {
		w := newCross(t, on)
		planned := plannedBy(w)
		before := w.files()

		w.must(w.service().Apply(planned.ID))
		w.tidy("applied")
		for _, step := range planned.Steps {
			if step.Kind != model.StepMove {
				continue
			}
			info, err := os.Stat(w.path(step.To))
			w.must(err)
			if !info.ModTime().Equal(oldTime) || info.Mode().Perm() != 0o640 {
				t.Errorf("in the trash: %v %v", info.ModTime(), info.Mode())
			}
		}

		_, err := w.service().Undo(planned.ID)
		w.must(err)
		w.tidy("undone")
		if got := w.files(); !maps.Equal(got, before) {
			t.Errorf("after undo:\n%v\nwant\n%v", got, before)
		}
	})
}

// everyTrip runs try for a mishap of each kind at each operation, until a
// run is through before its mishap.
func everyTrip(from int, ways []how, try func(at trip) (came bool)) {
	for _, way := range ways {
		for at := from; try(trip{at: at, how: way}); at++ {
			continue
		}
	}
}

var allWays = []how{failBefore, failAfter, failHalf, crashBefore, crashAfter, crashHalf}

// Whatever goes wrong at whatever operation: after the next start the
// change is done or taken back as a whole, and undo gives the old files.
func TestCrossEveryMishap(t *testing.T) {
	forCross(t, func(t *testing.T, on disks, plannedBy func(w crossWorld) model.Change) {
		everyTrip(0, allWays, func(at trip) bool {
			w := newCross(t, on)
			planned := plannedBy(w)
			before, what := w.files(), fmt.Sprintf("%+v", at)

			writer, tripping := w.writer(at)
			var err error
			died := dies(func() { err = w.serviceOf(writer).Apply(planned.ID) })
			w.holds(what, planned.Steps[0].FromSum)
			w.must(w.service().Repair())
			w.tidy(what)

			switch state := w.state(planned.ID); {
			case state == model.StateApplied:
				if !died && err != nil {
					t.Errorf("%s: applied, but %v", what, err)
				}
				_, err := w.service().Undo(planned.ID)
				w.must(err)
				w.tidy(what)
			case died:
				t.Errorf("%s: state %s after a crash", what, state)
			case !died && !errors.Is(err, testkit.ErrFail):
				t.Errorf("%s: %v", what, err)
			}
			if got := w.files(); !maps.Equal(got, before) {
				t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
			}
			return tripping.done > 0
		})
	})
}

// The same for the undo.
func TestCrossUndoEveryMishap(t *testing.T) {
	forCross(t, func(t *testing.T, on disks, plannedBy func(w crossWorld) model.Change) {
		everyTrip(0, allWays, func(at trip) bool {
			w := newCross(t, on)
			planned := plannedBy(w)
			before, what := w.files(), fmt.Sprintf("%+v", at)
			w.must(w.service().Apply(planned.ID))
			applied := w.files()

			writer, tripping := w.writer(at)
			dies(func() { _, _ = w.serviceOf(writer).Undo(planned.ID) })
			w.holds(what, planned.Steps[0].FromSum)
			w.must(w.service().Repair())
			w.tidy(what)

			if w.state(planned.ID) == model.StateApplied {
				if got := w.files(); !maps.Equal(got, applied) {
					t.Errorf("%s: failed undo left\n%v\nwant\n%v", what, got, applied)
				}
				_, err := w.service().Undo(planned.ID)
				w.must(err)
			}
			if got := w.files(); !maps.Equal(got, before) {
				t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
			}
			return tripping.done > 0
		})
	})
}

// A step fails, and while it is taken back a second mishap comes: the next
// start goes on. Only over a played boundary: the state on the
// disk is the same, and there are many.
func TestCrossTwoMishaps(t *testing.T) {
	for kind, plannedBy := range crossKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			everyTrip(0, []how{failBefore, failAfter}, func(first trip) bool {
				came := false
				everyTrip(first.at+1, allWays, func(second trip) bool {
					w := newCross(t, played)
					planned := plannedBy(w)
					before, what := w.files(), fmt.Sprintf("%+v, %+v", first, second)

					writer, tripping := w.writer(first, second)
					dies(func() { _ = w.serviceOf(writer).Apply(planned.ID) })
					came = came || tripping.done > 0
					w.holds(what, planned.Steps[0].FromSum)
					w.must(w.service().Repair())
					w.tidy(what)
					// Dead before the log knew of the failure, it goes on.
					if w.state(planned.ID) == model.StateApplied {
						_, err := w.service().Undo(planned.ID)
						w.must(err)
					} else if state := w.state(planned.ID); state != model.StateFailed {
						t.Errorf("%s: state %s", what, state)
					}
					if got := w.files(); !maps.Equal(got, before) {
						t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
					}
					return tripping.done > 1
				})
				return came
			})
		})
	}
}

// The program dies again while it repairs: the start after that does it.
func TestCrossCrashInRepair(t *testing.T) {
	everyTrip(0, []how{crashAfter}, func(first trip) bool {
		came := false
		everyTrip(0, []how{crashBefore, crashAfter, crashHalf}, func(second trip) bool {
			w := newCross(t, played)
			planned := crossKinds["import"](w)
			before, what := w.files(), fmt.Sprintf("%+v, %+v", first, second)

			writer, tripping := w.writer(first)
			dies(func() { _ = w.serviceOf(writer).Apply(planned.ID) })
			came = came || tripping.done > 0
			writer, tripping = w.writer(second)
			dies(func() { _ = w.serviceOf(writer).Repair() })
			w.holds(what, planned.Steps[0].FromSum)
			w.must(w.service().Repair())
			w.tidy(what)

			_, err := w.service().Undo(planned.ID)
			w.must(err)
			if got := w.files(); !maps.Equal(got, before) {
				t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
			}
			return tripping.done > 0
		})
		return came
	})
}

// Someone puts another file in the place of the source or the target after
// a crash, even one that is byte for byte the same: it is never removed. The
// change is stuck until the owner took it away, and then goes back.
func TestCrossForeignFile(t *testing.T) {
	for _, on := range boundaries(t) {
		for _, same := range []bool{true, false} {
			for _, atTarget := range []bool{true, false} {
				tried := 0
				everyTrip(0, []how{crashAfter}, func(at trip) bool {
					w := newCross(t, on)
					planned := crossKinds["import"](w)
					move := planned.Steps[1]
					before, what := w.files(), fmt.Sprintf("%s, %d, same %t, target %t", on.name, at.at, same, atTarget)
					foreign, err := os.ReadFile(w.path(move.From))
					w.must(err)
					if !same {
						foreign = []byte("other")
					}

					writer, tripping := w.writer(at)
					died := dies(func() { _ = w.serviceOf(writer).Apply(planned.ID) })
					odd := w.path(move.From)
					if atTarget {
						odd = w.path(move.To)
					}
					if _, err := os.Lstat(odd); err == nil || !died {
						return tripping.done > 0
					}
					tried++
					w.must(errors.Join(os.MkdirAll(filepath.Dir(odd), 0o755), os.WriteFile(odd, foreign, 0o644)))
					there, err := os.Stat(odd)
					w.must(err)

					if err := w.service().Repair(); err == nil {
						t.Errorf("%s: repaired", what)
					}
					now, err := os.Stat(odd)
					if err != nil || !os.SameFile(there, now) || w.state(planned.ID) != model.StateStuck {
						t.Errorf("%s: the other file: %v, state %s", what, err, w.state(planned.ID))
					}

					w.must(os.Remove(odd))
					w.must(w.service().Retry(planned.ID))
					w.tidy(what)
					if got := w.files(); !maps.Equal(got, before) {
						t.Errorf("%s:\n%v\nwant\n%v", what, got, before)
					}
					return true
				})
				if tried < 2 {
					t.Errorf("%s: only %d places tried", on.name, tried)
				}
			}
		}
	}
}

// moving is one file and the step that takes it over the boundary.
func (w crossWorld) moving() model.Step {
	w.t.Helper()
	wish := w.track(place(model.RootLibrary, "A/1.flac"))
	return model.Step{Kind: model.StepMove, From: wish.Track.Place, To: place(model.RootTrash, "x/1.flac"), FromSum: wish.Sum}
}

// What the step refuses leaves source and target as they are.
func TestCrossRefuses(t *testing.T) {
	for _, on := range boundaries(t) {
		for name, c := range map[string]struct {
			spoil func(w crossWorld, step *model.Step, writer *apply.Writer) error
			want  string
		}{
			"target there": {func(w crossWorld, step *model.Step, _ *apply.Writer) error {
				to := w.path(step.To)
				return errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, []byte("mine"), 0o644))
			}, apply.ErrExists.Error()},
			"another file than planned": {func(_ crossWorld, step *model.Step, _ *apply.Writer) error {
				step.FromSum = "other"
				return nil
			}, "differs"},
			"damaged copy": {func(w crossWorld, _ *model.Step, writer *apply.Writer) error {
				writer.UseCopy(func(_, to string) error { return os.WriteFile(to, []byte("damaged"), 0o644) })
				return nil
			}, "differs"},
			"source replaced meanwhile": {func(w crossWorld, step *model.Step, writer *apply.Writer) error {
				from := w.path(step.From)
				writer.UseCopy(func(_, to string) error {
					// The same bytes in another file.
					return errors.Join(goCopy(from, to), goCopy(from, from+".new"), os.Rename(from+".new", from))
				})
				return nil
			}, "changed during the move"},
			"no rsync": {func(_ crossWorld, _ *model.Step, writer *apply.Writer) error {
				writer.UseCopy(nil)
				return nil
			}, "needs rsync"},
			"link": {func(w crossWorld, step *model.Step, _ *apply.Writer) error {
				from := w.path(step.From)
				return errors.Join(os.Rename(from, from+".real"), os.Symlink("1.flac.real", from))
			}, "plain file"},
		} {
			w := newCross(t, on)
			step := w.moving()
			writer := apply.New(w.folders, apply.Writable)
			writer.UseCopy(on.copy)
			w.must(c.spoil(w, &step, writer))
			writer.Hook(on.apart(w.folders), smooth)
			before := w.contents()

			if err := writer.Do(step); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %s: %v, want %q", on.name, name, err, c.want)
			}
			w.tidy(name)
			if got := w.contents(); !maps.Equal(got, before) {
				t.Errorf("%s, %s:\n%v\nwant\n%v", on.name, name, got, before)
			}
		}
	}
}

// contents is every file of all folders with its hash.
func (w crossWorld) contents() map[string]string {
	w.t.Helper()
	out := map[string]string{}
	for _, dir := range w.folders {
		for path, sum := range testkit.Tree(w.t, dir) {
			if sum != "folder" {
				out[path] = sum
			}
		}
	}
	return out
}

// Someone writes on into the original while it is moved: what was written
// is not thrown away, at whatever moment it came, and the import goes back
// as a whole, without a copy left in the trash.
func TestCrossKeepsLateWrites(t *testing.T) {
	for _, on := range boundaries(t) {
		for at := range 3 {
			w, what := newCross(t, on), fmt.Sprintf("%s, %d", on.name, at)
			planned := crossKinds["import"](w)
			move := planned.Steps[1]
			open, err := os.OpenFile(w.path(move.From), os.O_APPEND|os.O_WRONLY, 0)
			w.must(err)
			defer open.Close()

			late := &lateWriter{open: open, at: at}
			writer := apply.New(w.folders, apply.Writable)
			writer.UseCopy(on.copy)
			writer.Hook(on.apart(w.folders), late.around)
			if err := w.serviceOf(writer).Apply(planned.ID); err == nil {
				t.Errorf("%s: applied", what)
			}

			data, err := os.ReadFile(w.path(move.From))
			if err != nil || !strings.HasSuffix(string(data), lateText) {
				t.Errorf("%s: the late write is lost: %v", what, err)
			}
			if _, err := os.Lstat(w.path(move.To)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: the copy is left in the trash (%v)", what, err)
			}
			if state := w.state(planned.ID); state != model.StateFailed {
				t.Errorf("%s: state %s", what, state)
			}
			w.tidy(what)
		}
	}
}

const lateText = "late"

// lateWriter writes into an open file after operation number at.
type lateWriter struct {
	open  *os.File
	at    int
	count int
}

func (l *lateWriter) around(_, path string, do func() error) error {
	err := do()
	if errors.Is(err, syscall.EXDEV) || filepath.Base(path) == model.OwnPrefix+"probe" {
		return err
	}
	now := l.count
	l.count++
	if now != l.at {
		return err
	}
	_, late := l.open.WriteString(lateText)
	return errors.Join(err, late)
}

// Without rsync a trash on another file system is refused before anything
// is written; with it, it is fine. No probe stays behind.
func TestCrossTrashable(t *testing.T) {
	for _, on := range boundaries(t) {
		w := newCross(t, on)
		before := w.contents()
		for _, root := range []model.Root{model.RootInbox, model.RootLibrary} {
			with, _ := w.writer()
			if err := with.Trashable(root); err != nil {
				t.Errorf("%s, %s: %v", on.name, root, err)
			}
			without := apply.New(w.folders, apply.Writable)
			without.Hook(on.apart(w.folders), smooth)
			if err := without.Trashable(root); !errors.Is(err, syscall.EXDEV) || !strings.Contains(err.Error(), "rsync") {
				t.Errorf("%s, %s without rsync: %v", on.name, root, err)
			}
		}
		if got := w.contents(); !maps.Equal(got, before) {
			t.Errorf("%s: a probe is left: %v", on.name, got)
		}
	}
}

// A probe a crash left in the trash does not stop every later change.
func TestOldProbe(t *testing.T) {
	folders := testkit.Folders(t)
	if err := os.WriteFile(filepath.Join(folders[model.RootTrash], model.OwnPrefix+"probe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	unlock, err := apply.New(folders, apply.Writable).Lock()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

// The name of a half file fits everywhere, is another one for each file, and
// a short one can be read.
func TestTempName(t *testing.T) {
	const encrypted = 143 // the longest name of eCryptfs, in bytes
	if got := apply.Temp("/a/01.flac"); got != "/a/.kontor-01.flac" {
		t.Errorf("short: %s", got)
	}
	seen := map[string]bool{}
	for _, name := range []string{
		strings.Repeat("a", 123) + ".flac", strings.Repeat("a", 124) + ".flac", strings.Repeat("a", 125) + ".flac",
		longName, strings.Replace(longName, "x", "y", 1), strings.Repeat("a", 100) + "." + strings.Repeat("b", 150),
	} {
		got := filepath.Base(apply.Temp("/a/" + name))
		if len(got) > encrypted || !strings.HasPrefix(got, model.OwnPrefix) || seen[got] {
			t.Errorf("%d bytes: %s", len(name), got)
		}
		if ext := filepath.Ext(name); ext == ".flac" && filepath.Ext(got) != ext {
			t.Errorf("no extension: %s", got)
		}
		seen[got] = true
	}
}
