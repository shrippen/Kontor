package books

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const dramas = "Dramas"

// many is two libraries with a book each, both originals checked: Fog of
// Novels, Sea of Dramas. They share inbox, trash and backup.
type manySite struct {
	s               *Service
	care            *Care
	backup, trash   string
	libraries       map[string]string // folder by name
	changes         map[string]*change.Service
	logs            map[string]*repos.Changes
	serve, shutDown func()
}

func many(t *testing.T) manySite {
	t.Helper()
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	d, shared := testkit.Database(t), testkit.Folders(t)
	shared[model.RootBackup] = t.TempDir()
	w := manySite{backup: shared[model.RootBackup], trash: shared[model.RootTrash], libraries: map[string]string{}, changes: map[string]*change.Service{}, logs: map[string]*repos.Changes{}}
	music := testkit.Folders(t)
	all := change.Libraries{model.MusicLibrary: change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(music, apply.Writable), music)}
	var libs []Library
	for _, name := range []string{novels, dramas} {
		folders := maps.Clone(shared)
		if name == dramas {
			folders[model.RootLibrary] = t.TempDir()
		}
		lib := libraryOn(d, name, folders)
		lib.Changes = change.New(repos.NewChanges(d).Of(name), lib.Marks, apply.New(folders, apply.Writable), folders)
		libs = append(libs, lib)
		w.libraries[name], w.changes[name], w.logs[name], all[name] = folders[model.RootLibrary], lib.Changes, repos.NewChanges(d).Of(name), lib.Changes
		if err := all.Adopt(name); err != nil {
			t.Fatal(err)
		}
	}
	w.s = New(libs)
	w.s.UseOriginals(repos.NewOriginals(d), shared)
	w.s.UseDecoder(program, jobs.New())
	queue := jobs.New()
	w.s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
	w.care = NewCare(w.s)

	sea := []string{"-metadata", "album=Sea"}
	noise(t, filepath.Join(w.libraries[novels], checkedBook), "12", "12")
	noise(t, filepath.Join(w.libraries[dramas], seaBook), "8", "8", sea...)
	noise(t, filepath.Join(w.backup, partOne), "12", "12")
	noise(t, filepath.Join(w.backup, "Sea/1.mp3"), "8", "8", sea...)
	w.read(t)
	if err := w.s.checkOriginals(context.Background()); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	started := false
	w.serve = func() {
		started = true
		go func() { queue.Serve(ctx); close(done) }()
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
	w.shutDown = func() {
		stop()
		if started {
			<-done
		}
	}
	t.Cleanup(w.shutDown)
	return w
}

func (w manySite) read(t *testing.T) {
	t.Helper()
	for _, name := range w.s.Names() {
		if _, err := w.s.Scan(context.Background(), name, atOnce); err != nil {
			t.Fatal(err)
		}
	}
}

// picks are the ready originals as the page shows them.
func (w manySite) picks(t *testing.T, names ...string) (out []OriginalPick) {
	t.Helper()
	found, err := w.s.Review()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		for _, one := range found.Ready {
			if one.Name == name {
				out = append(out, OriginalPick{Name: name, Book: one.Books[0], Seen: one.Seen})
			}
		}
	}
	if len(out) != len(names) {
		t.Fatalf("not ready: %v of %v", names, review(t, w.s))
	}
	return out
}

// ended waits for the run and tells how it ended.
func (w manySite) ended(t *testing.T) string {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); w.care.Retiring().Running; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run does not end")
		}
	}
	now := w.care.Retiring()
	out := fmt.Sprintf("%d of %d", now.Done, now.Total)
	for _, one := range now.Skipped {
		out += ", " + one.Folder + " " + string(one.Why)
	}
	if now.Err != "" {
		out += ", ended"
	}
	return out
}

func (w manySite) run(t *testing.T, picks []OriginalPick) string {
	t.Helper()
	if err := w.care.AskRetireAll(picks); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

func (w manySite) back(t *testing.T) string {
	t.Helper()
	if err := w.care.AskRetireBack(w.care.Retiring().Run); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

// files is what backup holds below itself, without the mark.
func (w manySite) files(t *testing.T) map[string]string {
	t.Helper()
	out := testkit.Tree(t, w.backup)
	delete(out, filepath.Join(w.backup, model.OwnPrefix+"backup"))
	delete(out, w.backup)
	return out
}

func (w manySite) there(name string) bool {
	_, err := os.Stat(filepath.Join(w.backup, name))
	return err == nil
}

// during has act called under the lock of the writer, before the first step of
// each original of a run, the n-th from 1.
func (w manySite) during(act func(n int) error) {
	n := 0
	for _, changes := range w.changes {
		changes.Guard(func(planned model.Change) error {
			n++
			if err := act(n); err != nil {
				return err
			}
			return w.s.mayStore(planned)
		})
	}
}

func TestRetireAllAndBack(t *testing.T) {
	w := many(t)
	w.serve()
	before := w.files(t)

	next := map[string]int64{}
	for name, log := range w.logs {
		next[name], _ = log.NextRun()
	}
	if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "2 of 2" {
		t.Fatal(got)
	}
	run := w.care.Retiring().Run
	// Above what a run of a library that waits may have taken.
	for name, taken := range next {
		if run <= taken {
			t.Errorf("run %d, %s may have %d", run, name, taken)
		}
	}
	stand, err := w.care.RetiredIn(run)
	if err != nil || len(stand) != 2 || stand[0].Library == stand[1].Library || len(w.files(t)) > 0 {
		t.Fatalf("%+v, %v, %v", stand, err, w.files(t))
	}
	// Each counts on from there.
	for name, log := range w.logs {
		if next, err := log.NextRun(); err != nil || next != run+1 {
			t.Errorf("%s: %d, %v after %d", name, next, err, run)
		}
	}

	if got := w.back(t); got != "2 of 2" {
		t.Fatal(got)
	}
	if !maps.Equal(w.files(t), before) {
		t.Error(w.files(t))
	}
	if err := w.care.AskRetireBack(run); !errors.Is(err, ErrNoneBack) {
		t.Error(err)
	}
}

// Only what was picked and confirmed goes; a name counts once.
func TestRetireAllPicked(t *testing.T) {
	w := many(t)
	w.serve()
	fog := w.picks(t, "Fog")[0]
	sea := w.picks(t, "Sea")[0]

	stale := sea
	stale.Seen = "other"
	nowhere := OriginalPick{Name: "Nowhere", Book: fog.Book}
	elsewhere := OriginalPick{Name: "Rain", Book: BookAt{Library: "none"}}
	if got := w.run(t, []OriginalPick{stale, fog, nowhere, fog, elsewhere}); got != "1 of 4, Rain gone, Nowhere gone, Sea changed" {
		t.Error(got)
	}
	if w.there("Fog") || !w.there("Sea") {
		t.Error(w.files(t))
	}

	other := sea
	other.Book = fog.Book
	if got := w.run(t, []OriginalPick{other}); got != "0 of 1, Sea changed" {
		t.Error(got)
	}
	if err := w.care.AskRetireAll(nil); !errors.Is(err, ErrNonePicked) {
		t.Error(err)
	}
}

// What changes while the run goes on stays, the rest goes on.
func TestRetireAllChanging(t *testing.T) {
	w := many(t)
	w.serve()
	w.during(func(n int) error {
		if n == 1 {
			noise(t, filepath.Join(w.backup, "Sea/2.mp3"), "2", "2")
		}
		return nil
	})
	if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "1 of 2, Sea changed" {
		t.Error(got)
	}
	if w.there("Fog") || !w.there("Sea/1.mp3") || !w.there("Sea/2.mp3") {
		t.Error(w.files(t))
	}
}

// locking tells of each time the lock of the writer is taken.
type locking struct {
	change.Writer
	locked func()
}

func (l locking) Lock() (func(), error) {
	l.locked()
	return l.Writer.Lock()
}

// Stop lets the original it is at go, and no other.
func TestRetireAllStopped(t *testing.T) {
	w := many(t)
	locks := 0
	for name, lib := range w.s.shelves {
		writer := locking{Writer: apply.New(lib.Folders, apply.Writable), locked: func() {
			// The second is within Fog, before its files are read.
			if locks++; locks == 2 {
				w.care.StopRetiring()
			}
		}}
		lib.Changes = change.New(w.logs[name], lib.Marks, writer, lib.Folders)
		lib.Changes.Guard(w.s.mayStore)
	}
	w.serve()
	if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "1 of 2" {
		t.Error(got)
	}
	if w.there("Fog") || !w.there("Sea") {
		t.Error(w.files(t))
	}
}

// A restart ends the run; what went can still be brought back.
func TestRetireAllRestart(t *testing.T) {
	w := many(t)
	before := w.files(t)
	w.serve()
	begun := make(chan struct{})
	w.during(func(int) error {
		close(begun)
		time.Sleep(100 * time.Millisecond) // the end comes while it is at Fog
		return nil
	})
	if err := w.care.AskRetireAll(w.picks(t, "Fog", "Sea")); err != nil {
		t.Fatal(err)
	}
	run := w.care.Retiring().Run
	<-begun
	w.shutDown()
	if w.there("Fog") || !w.there("Sea") {
		t.Fatal(w.files(t))
	}

	// Anew: nothing but the history knows of the run.
	queue := jobs.New()
	w.s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
	w.care = NewCare(w.s)
	go queue.Serve(t.Context())
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	if err := w.care.AskRetireBack(run); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "1 of 1" || !maps.Equal(w.files(t), before) {
		t.Error(got, w.files(t))
	}
}

// A disk that is gone or full ends the run: nothing is tried one by one.
func TestRetireAllHalts(t *testing.T) {
	away := func(t *testing.T, folder string) {
		if err := errors.Join(os.Rename(folder, folder+".away"), os.Mkdir(folder, 0o755)); err != nil {
			t.Fatal(err)
		}
	}
	for name, fail := range map[string]func(t *testing.T, w manySite) error{
		"backup gone":  func(t *testing.T, w manySite) error { away(t, w.backup); return nil },
		"library gone": func(t *testing.T, w manySite) error { away(t, w.libraries[novels]); return nil },
		"disk full":    func(*testing.T, manySite) error { return fmt.Errorf("copy: %w", syscall.ENOSPC) },
	} {
		t.Run(name, func(t *testing.T) {
			w := many(t)
			w.serve()
			calls := 0
			w.during(func(int) error {
				if calls++; calls > 1 {
					return nil // Sea is not to be tried at all
				}
				return fail(t, w)
			})
			// Fog is the first, of Novels.
			if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "0 of 2, ended" || calls != 1 {
				t.Error(got, calls, w.care.Retiring().Err)
			}
		})
	}
}

func TestRetireAllReadOnly(t *testing.T) {
	w := many(t)
	picks := w.picks(t, "Fog", "Sea")
	// Read-only, nothing serves the queue.
	if err := w.care.AskRetireAll(picks); !errors.Is(err, ErrReadOnly) {
		t.Error(err)
	}

	for name, folders := range w.s.shelves {
		folders.Changes = change.New(w.logs[name], folders.Marks, apply.New(folders.Folders, apply.ReadOnly), folders.Folders)
	}
	w.serve()
	if got := w.run(t, picks); got != "0 of 2, ended" || !w.there("Fog") {
		t.Error(got)
	}
}

// Taking back brings all that can still come and names the rest.
func TestRetireBackPartly(t *testing.T) {
	w := many(t)
	w.serve()
	if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "2 of 2" {
		t.Fatal(got)
	}
	run := w.care.Retiring().Run
	noise(t, filepath.Join(w.backup, partOne), "2", "2")
	if got := w.back(t); got != "1 of 2, Fog occupied" || !w.there("Sea/1.mp3") {
		t.Fatal(got)
	}

	// The trash is emptied.
	if err := errors.Join(os.RemoveAll(filepath.Join(w.backup, "Fog")), os.RemoveAll(w.trash), os.Mkdir(w.trash, 0o755)); err != nil {
		t.Fatal(err)
	}
	if err := w.care.AskRetireBack(run); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 1, Fog trash" {
		t.Error(got, w.care.Retiring())
	}
}

// Without the lasting mark backup may be an empty mount point.
func TestRetireBackUnmarked(t *testing.T) {
	w := many(t)
	w.serve()
	if got := w.run(t, w.picks(t, "Fog", "Sea")); got != "2 of 2" {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(w.backup, model.OwnPrefix+"backup")); err != nil {
		t.Fatal(err)
	}
	if got := w.back(t); got != "0 of 2, ended" || !strings.Contains(w.care.Retiring().Err, "is it mounted?") {
		t.Error(got, w.care.Retiring().Err)
	}
	if len(w.files(t)) > 0 {
		t.Error(w.files(t))
	}
}

// The button of a row and a run take the same way, one after the other.
func TestRetireAllAndButton(t *testing.T) {
	for _, first := range []string{"button", "run"} {
		t.Run(first, func(t *testing.T) {
			w := many(t)
			picks := w.picks(t, "Fog", "Sea")
			// Both wait before the queue begins.
			release := make(chan struct{})
			w.serve()
			if err := w.s.in.Fixes.Add(jobs.Job{Kind: "wait", Run: func(context.Context) error { <-release; return nil }}); err != nil {
				t.Fatal(err)
			}
			button := func() {
				if err := w.s.AskRetire("Fog", picks[0].Book); err != nil {
					t.Fatal(err)
				}
			}
			all := func() {
				if err := w.care.AskRetireAll(picks); err != nil {
					t.Fatal(err)
				}
			}
			if first == "button" {
				button()
				all()
			} else {
				all()
				button()
			}
			if err := w.care.AskRetireAll(picks); !errors.Is(err, ErrNotNow) {
				t.Error("pressed twice:", err)
			}
			// Nothing of a library goes back while the run is not over.
			if w.care.CanBack(novels) {
				t.Error("a run can be taken back meanwhile")
			}
			close(release)

			want := map[string]string{"button": "1 of 2, Fog gone", "run": "2 of 2"}[first]
			if got := w.ended(t); got != want {
				t.Error(got)
			}
			settle(t, w.s, "Fog")
			found, err := w.s.Review()
			if err != nil || found.Refused != nil {
				t.Errorf("%+v, %v", found.Refused, err)
			}
		})
	}
}

// While a library or backup is read, a picked original has to wait, not stay.
func TestRetireAllWaits(t *testing.T) {
	pick := OriginalPick{Name: "Fog", Book: shownFor("Fog"), Seen: "x"}
	match := Match{Name: "Fog", Kind: MatchUnsure, Books: []BookAt{pick.Book}, Seen: "x"}
	for why, want := range map[MatchWhy]error{WhyLibraries: errBusy, WhyBackup: errBusy, WhyLength: ErrNotReady} {
		match.Why = why
		if err := mayGoAs(match, true, pick); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", why, err, want)
		}
	}
}

// A scan and the check of the originals beside a run hold up neither.
func TestRetireAllBesideReading(t *testing.T) {
	w := many(t)
	w.serve()
	picks := w.picks(t, "Fog", "Sea")
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A few rounds: without end, the run would find no moment with all read.
		for range 4 {
			for _, name := range w.s.Names() {
				if _, err := w.s.Scan(ctx, name, atOnce); err != nil && ctx.Err() == nil {
					t.Log(err)
				}
			}
			if err := w.s.checkOriginals(ctx); err != nil && ctx.Err() == nil {
				t.Log(err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()

	got := w.run(t, picks)
	stop()
	<-done
	if got != "2 of 2" {
		t.Error(got, w.care.Retiring().Err)
	}
}
