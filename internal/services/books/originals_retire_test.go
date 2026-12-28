package books

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// Originals says of each original of the last scan which book of which library
// it is the source of, and what checking the two found: what the tests ask.
func (s *Service) Originals() ([]Match, error) {
	if s.backup == nil {
		return nil, ErrNoBackup
	}
	found, err := s.compare()
	return found.matches, err
}

// retiring is twoChecked with both checked and a queue for the buttons; serve
// starts it.
func retiring(t *testing.T) (s *Service, library, backup string, log *repos.Changes, serve func()) {
	t.Helper()
	s, _, library, backup, log = twoChecked(t)
	if err := s.checkOriginals(context.Background()); err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { stop(); <-done })
	started := false
	t.Cleanup(func() {
		if !started {
			close(done)
		}
	})
	serve = func() {
		started = true
		go func() { queue.Serve(ctx); close(done) }()
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
	return s, library, backup, log, serve
}

// shownFor is the book the row of an original names.
func shownFor(name string) BookAt { return BookAt{Library: novels, Folder: "Ann Lee/" + name} }

// press presses the button of an original and waits for the job.
func press(t *testing.T, s *Service, name string) {
	t.Helper()
	if err := s.AskRetire(name, shownFor(name)); err != nil {
		t.Fatal(err)
	}
	settle(t, s, name)
}

func settle(t *testing.T, s *Service, name string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); s.moving(name); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the job does not end")
		}
	}
}

// review names the originals of each group of the page.
func review(t *testing.T, s *Service) string {
	t.Helper()
	found, err := s.Review()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, group := range []struct {
		name string
		list []Match
	}{{"ready", found.Ready}, {"unchecked", found.Unchecked}, {"unsure", found.Unsure}, {"nobook", found.NoBook}, {"failed", found.Failed}} {
		for _, one := range group.list {
			out = append(out, group.name+" "+one.Name)
		}
	}
	return strings.Join(out, ", ")
}

func changesOf(t *testing.T, log *repos.Changes) []model.Change {
	t.Helper()
	found, err := log.List(20)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestRetireByButton(t *testing.T) {
	s, library, backup, log, serve := retiring(t)
	serve()
	before, books := testkit.Tree(t, backup), testkit.Tree(t, library)
	wantState(t, review(t, s), "ready Fog, ready Sea")

	press(t, s, "Fog")
	// Gone at once, and the other stays ready: no library is read for this.
	wantState(t, review(t, s), "ready Sea")
	if _, err := os.Stat(filepath.Join(backup, "Fog")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("still there: %v", err)
	}
	if !maps.Equal(testkit.Tree(t, library), books) {
		t.Error("the library changed")
	}
	// A second press finds it gone and does nothing.
	press(t, s, "Fog")
	done := changesOf(t, log)
	if len(done) != 1 || done[0].State != model.StateApplied || done[0].Folder != "backup:Fog" {
		t.Fatalf("%+v", done)
	}

	// Taken back, it is there again; a move sets its ctime, so it wants a check.
	if _, err := s.shelves[novels].Changes.Undo(done[0].ID); err != nil {
		t.Fatal(err)
	}
	got := testkit.Tree(t, backup)
	delete(got, filepath.Join(backup, model.OwnPrefix+"backup")) // the lasting mark
	if len(got) != len(before) {
		t.Errorf("backup: %v", got)
	}
	if err := s.readJob(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, review(t, s), "ready Sea, unchecked Fog")
	if err := s.checkOriginals(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, review(t, s), "ready Fog, ready Sea")
}

// Scanned while it is gone, the catalogue drops it: the page has backup read
// once an original came back.
func TestRetiredComesBack(t *testing.T) {
	s, _, _, log, serve := retiring(t)
	serve()
	s.UseDecoder(s.backup.decoder, jobs.New()) // never served: its jobs wait
	press(t, s, "Fog")
	readOriginals(t, s, 0)
	wantState(t, review(t, s), "ready Sea")
	if s.backup.queue.Busy(askRead, "") {
		t.Error("read for a retired one")
	}

	if _, err := s.shelves[novels].Changes.Undo(changesOf(t, log)[0].ID); err != nil {
		t.Fatal(err)
	}
	review(t, s)
	if !s.backup.queue.Busy(askRead, "") {
		t.Error("not read")
	}
}

// Pressed twice while it waits, one change.
func TestRetireTwice(t *testing.T) {
	s, _, _, log, serve := retiring(t)
	// The queue does not run yet, but counts as serving only once it does.
	blocked := make(chan struct{})
	if err := s.in.Fixes.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { <-blocked; return nil }}); err != nil {
		t.Fatal(err)
	}
	serve()
	for range 2 {
		if err := s.AskRetire("Fog", shownFor("Fog")); err != nil {
			t.Fatal(err)
		}
	}
	if found, err := s.Review(); err != nil || !found.Moving["Fog"] {
		t.Errorf("%+v, %v", found.Moving, err)
	}
	close(blocked)
	settle(t, s, "Fog")
	if got := changesOf(t, log); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	when := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

func rename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

func originalOf(t *testing.T, s *Service, name string) model.Original {
	t.Helper()
	all, err := s.backup.store.All()
	i := slices.IndexFunc(all, func(one model.Original) bool { return one.Name == name })
	if err != nil || i < 0 {
		t.Fatalf("%s: %v", name, err)
	}
	return all[i]
}

// The database still says that Fog may go, the disk says otherwise: nothing is
// moved, and it wants a new check.
func TestRetireRefusedByDisk(t *testing.T) {
	cases := map[string]func(t *testing.T, library, backup string){
		"original changed": func(t *testing.T, _, backup string) { touch(t, filepath.Join(backup, partOne)) },
		"original gone":    func(t *testing.T, _, backup string) { remove(t, filepath.Join(backup, "Fog")) },
		"original added":   func(t *testing.T, _, backup string) { write(t, filepath.Join(backup, "Fog/3.mp3"), "x") },
		"m4b changed":      func(t *testing.T, library, _ string) { touch(t, filepath.Join(library, checkedBook)) },
		"m4b gone":         func(t *testing.T, library, _ string) { remove(t, filepath.Join(library, checkedBook)) },
		"audio added":      func(t *testing.T, library, _ string) { write(t, filepath.Join(library, "Ann Lee/Fog/more.mp3"), "x") },
		"audio on a disc":  func(t *testing.T, library, _ string) { write(t, filepath.Join(library, "Ann Lee/Fog/CD2/1.mp3"), "x") },
		"book renamed": func(t *testing.T, library, _ string) {
			rename(t, filepath.Join(library, "Ann Lee/Fog"), filepath.Join(library, "Ann Lee/Mist"))
		},
		"m4b touched, ctime": func(t *testing.T, library, _ string) {
			if err := os.Chmod(filepath.Join(library, checkedBook), 0o640); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s, library, backup, log, serve := retiring(t)
			serve()
			time.Sleep(20 * time.Millisecond) // a ctime of its own
			change(t, library, backup)
			tree := testkit.Tree(t, backup)

			press(t, s, "Fog")
			found, err := s.Review()
			if err != nil || found.Refused == nil || found.Refused.Why != refusedChanged {
				t.Fatalf("%+v, %v", found.Refused, err)
			}
			if len(changesOf(t, log)) != 0 || !maps.Equal(testkit.Tree(t, backup), tree) {
				t.Error("something moved")
			}
			if slices.ContainsFunc(found.Ready, func(m Match) bool { return m.Name == "Fog" }) {
				t.Error("still ready")
			}
		})
	}
}

// What the database tells already is refused at once.
func TestRetireRefusedByCatalogue(t *testing.T) {
	cases := map[string]struct {
		do   func(t *testing.T, s *Service, backup string)
		name string
		book BookAt
		want error
	}{
		"not checked": {func(t *testing.T, s *Service, _ string) {
			if err := s.backup.store.PutCheck(model.OriginalCheck{Name: "Fog", Verdict: model.CheckOpen}); err != nil {
				t.Fatal(err)
			}
		}, "Fog", shownFor("Fog"), ErrNotReady},
		"stale": {func(t *testing.T, s *Service, backup string) {
			touch(t, filepath.Join(backup, partOne))
			readOriginals(t, s, 1)
		}, "Fog", shownFor("Fog"), ErrNotReady},
		"another book shown": {func(*testing.T, *Service, string) {}, "Fog", shownFor("Sea"), ErrNotReady},
		"unknown":            {func(*testing.T, *Service, string) {}, "Rain", shownFor("Fog"), ErrNoOriginal},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, _, backup, log, serve := retiring(t)
			serve()
			c.do(t, s, backup)
			if err := s.AskRetire(c.name, c.book); !errors.Is(err, c.want) {
				t.Errorf("%v", err)
			}
			if len(changesOf(t, log)) != 0 {
				t.Error("something moved")
			}
		})
	}
}

// Read-only, no queue of changes runs: no button, but the check goes on.
func TestRetireReadOnly(t *testing.T) {
	s, _, _, log, _ := retiring(t)
	if err := s.AskRetire("Fog", shownFor("Fog")); !errors.Is(err, ErrReadOnly) {
		t.Errorf("%v", err)
	}
	found, err := s.Review()
	if err != nil || found.CanMove || !found.CanCheck || len(found.Ready) != 2 {
		t.Errorf("%+v, %v", found, err)
	}
	if err := s.AskOriginals(); err != nil {
		t.Errorf("check: %v", err)
	}
	if len(changesOf(t, log)) != 0 {
		t.Error("something moved")
	}
}

// Whoever has a planned change applied, the guard asks all again.
func TestRetireGuarded(t *testing.T) {
	cases := map[string]struct {
		do   func(t *testing.T, s *Service, library, backup string)
		want error
	}{
		"m4b changed since the preview": {func(t *testing.T, _ *Service, library, _ string) {
			touch(t, filepath.Join(library, checkedBook))
		}, errDiffers},
		"original changed since": {func(t *testing.T, _ *Service, _, backup string) { touch(t, filepath.Join(backup, partOne)) }, errDiffers},
		// As after a restart, or in the command line: nothing is read.
		"nothing read": {func(_ *testing.T, s *Service, _, _ string) { s.backup.done.Store(0) }, errBusy},
		"a library is read": {func(_ *testing.T, s *Service, _, _ string) {
			s.shelves[novels].progress.set(Progress{Running: true})
		}, errBusy},
		"backup may lie in a library": {func(_ *testing.T, s *Service, _, _ string) {
			s.AskApart(func() error { return errDiffers })
		}, errDiffers},
		"no check": {func(t *testing.T, s *Service, _, _ string) {
			if err := s.backup.store.PutCheck(model.OriginalCheck{Name: "Fog", Verdict: model.CheckOpen}); err != nil {
				t.Fatal(err)
			}
		}, ErrNotReady},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, library, backup, log, _ := retiring(t)
			changes := s.shelves[novels].Changes
			held, err := s.heldOf(context.Background(), originalOf(t, s, "Fog"))
			if err != nil {
				t.Fatal(err)
			}
			planned, err := plan.Retire("Fog", held, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if planned, err = changes.Preview(planned, model.OriginOwner); err != nil {
				t.Fatal(err)
			}

			c.do(t, s, library, backup)
			tree := testkit.Tree(t, backup)
			if err := changes.Apply(planned.ID); !errors.Is(err, c.want) {
				t.Errorf("%v", err)
			}
			got := changesOf(t, log)
			if len(got) != 1 || got[0].State != model.StatePlanned || !maps.Equal(testkit.Tree(t, backup), tree) {
				t.Errorf("something moved: %+v", got)
			}
		})
	}
}

// The job waits for no scan: it says that something is being read.
func TestRetireDuringScan(t *testing.T) {
	s, _, backup, log, serve := retiring(t)
	blocked := make(chan struct{})
	if err := s.in.Fixes.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { <-blocked; return nil }}); err != nil {
		t.Fatal(err)
	}
	serve()
	if err := s.AskRetire("Fog", shownFor("Fog")); err != nil {
		t.Fatal(err)
	}
	s.shelves[novels].progress.set(Progress{Running: true})
	tree := testkit.Tree(t, backup)
	close(blocked)
	settle(t, s, "Fog")

	found, err := s.Review()
	if err != nil || found.Refused == nil || found.Refused.Why != refusedBusy {
		t.Fatalf("%+v, %v", found.Refused, err)
	}
	if len(changesOf(t, log)) != 0 || !maps.Equal(testkit.Tree(t, backup), tree) {
		t.Error("something moved")
	}
}

// An original goes while the check decodes another one; the run ends well.
func TestRetireDuringCheck(t *testing.T) {
	s, _, backup, log, serve := retiring(t)
	serve()
	decoder := s.backup.decoder.(*hooked)
	decoder.after = func(string) {
		decoder.after = nil
		press(t, s, "Sea")
	}
	touch(t, filepath.Join(backup, partOne)) // Fog wants a new check
	if err := s.checkOriginals(context.Background()); err != nil {
		t.Errorf("run: %v", err)
	}
	if got := changesOf(t, log); len(got) != 1 || got[0].State != model.StateApplied {
		t.Errorf("%+v", got)
	}
}

// serveChecks has the queue of the checks and reads run, as in the server.
func serveChecks(t *testing.T, s *Service) *jobs.Queue {
	t.Helper()
	queue := jobs.New()
	s.UseDecoder(s.backup.decoder, queue)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	return queue
}

func idle(t *testing.T, queue *jobs.Queue, kind jobs.Kind) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); queue.Busy(kind, ""); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the job does not end")
		}
	}
}

// A read of backup that failed is not ordered again by the page, however long
// it took, and the page says why.
func TestFailedReadStays(t *testing.T) {
	for name, slow := range map[string]bool{"fails at once": false, "fails slowly": true} {
		t.Run(name, func(t *testing.T) {
			s, _, backup, log, serve := retiring(t)
			serve()
			queue := serveChecks(t, s)
			press(t, s, "Fog")
			press(t, s, "Sea")
			done := changesOf(t, log) // newest first
			undo := func(c model.Change) {
				t.Helper()
				if _, err := s.shelves[novels].Changes.Undo(c.ID); err != nil {
					t.Fatal(err)
				}
			}
			undo(done[1])
			rename(t, backup, backup+".away")
			reads := s.backup.begun.Load()

			// Slow: the read waits for its turn while the page is asked again.
			if slow {
				s.backup.turn.Lock()
			}
			review(t, s)
			if slow {
				review(t, s)
				s.backup.turn.Unlock()
			}
			var found Review
			for range 6 {
				idle(t, queue, askRead)
				var err error
				if found, err = s.Review(); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.backup.begun.Load() - reads; got != 1 {
				t.Errorf("read %d times", got)
			}
			if found.Reading || found.ReadErr == "" {
				t.Errorf("reading %v, why %q", found.Reading, found.ReadErr)
			}

			// „Prüfen“ takes the reason away and reads anew; that fails too and is
			// not tried again.
			s.backup.turn.Lock()
			if err := s.AskOriginals(); err != nil {
				t.Fatal(err)
			}
			if asked, err := s.Review(); err != nil || asked.ReadErr != "" {
				t.Errorf("asked to check: %q, %v", asked.ReadErr, err)
			}
			s.backup.turn.Unlock()
			idle(t, queue, askCheck)
			review(t, s)
			idle(t, queue, askRead)
			if got := s.backup.begun.Load() - reads; got != 2 {
				t.Errorf("after the check: read %d times", got)
			}

			// Another original that comes back asks for it again.
			rename(t, backup+".away", backup)
			undo(done[0])
			review(t, s)
			idle(t, queue, askRead)
			if got := s.backup.begun.Load() - reads; got != 3 {
				t.Errorf("after another undo: read %d times", got)
			}
		})
	}
}

// blockFixes has the buttons wait until the returned func is called.
func blockFixes(t *testing.T, s *Service) func() {
	t.Helper()
	blocked := make(chan struct{})
	if err := s.in.Fixes.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { <-blocked; return nil }}); err != nil {
		t.Fatal(err)
	}
	return func() { close(blocked) }
}

// Pressed many times at once, one job.
func TestRetireAtOnce(t *testing.T) {
	for range 3 {
		s, _, _, log, serve := retiring(t)
		open := blockFixes(t, s)
		serve()
		start := make(chan struct{})
		var presses sync.WaitGroup
		for range 20 {
			presses.Go(func() {
				<-start
				if err := s.AskRetire("Fog", shownFor("Fog")); err != nil {
					t.Error(err)
				}
			})
		}
		close(start)
		presses.Wait()
		open()
		settle(t, s, "Fog")

		if found, err := s.Review(); err != nil || found.Refused != nil {
			t.Errorf("%+v, %v", found.Refused, err)
		}
		if got := changesOf(t, log); len(got) != 1 {
			t.Errorf("%d changes", len(got))
		}
	}
}

// Taken back while a check runs, it is not offered with its old check.
func TestUndoDuringCheck(t *testing.T) {
	s, _, _, log, serve := retiring(t)
	serve()
	s.UseDecoder(s.backup.decoder, jobs.New()) // never served: the check stays queued
	if err := s.AskOriginals(); err != nil {
		t.Fatal(err)
	}
	press(t, s, "Fog")
	wantState(t, review(t, s), "ready Sea")

	if _, err := s.shelves[novels].Changes.Undo(changesOf(t, log)[0].ID); err != nil {
		t.Fatal(err)
	}
	wantState(t, review(t, s), "ready Sea, unchecked Fog")
}

// The job asks again for the book that was confirmed.
func TestRetireForAnotherBook(t *testing.T) {
	s, library, backup, log, serve := retiring(t)
	open := blockFixes(t, s)
	serve()
	if err := s.AskRetire("Fog", shownFor("Fog")); err != nil {
		t.Fatal(err)
	}
	rename(t, filepath.Join(library, "Ann Lee/Fog"), filepath.Join(library, "Ann Lee/Mist"))
	scanned(t, s, Result{Books: 2, Read: 1, Gone: 1})
	if err := s.checkOriginals(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, review(t, s), "ready Fog, ready Sea") // now of the other folder
	tree := testkit.Tree(t, backup)
	open()
	settle(t, s, "Fog")

	found, err := s.Review()
	if err != nil || found.Refused == nil || found.Refused.Why != refusedNotYet {
		t.Errorf("%+v, %v", found.Refused, err)
	}
	if len(changesOf(t, log)) != 0 || !maps.Equal(testkit.Tree(t, backup), tree) {
		t.Error("something moved")
	}
}

// Without ffmpeg backup is read all the same; only the check is shut.
func TestReadWithoutDecoder(t *testing.T) {
	s, _, _, _, _ := retiring(t)
	s.backup.last.Store(nil) // as after a start
	queue := jobs.New()
	s.UseDecoder(nil, queue)

	found, err := s.Review()
	if err != nil || found.CanCheck || !found.Reading || !queue.Busy(askRead, "") {
		t.Errorf("%+v, %v", found, err)
	}
	if err := s.AskOriginals(); !errors.Is(err, ErrNoDecoder) {
		t.Errorf("check: %v", err)
	}
}

// What was remembered does not hold while a library is read.
func TestRememberedWhileRead(t *testing.T) {
	s, _, _, _, _ := retiring(t)
	s.UseBeat(func() (int64, error) { return 1, nil }) // nothing is written
	wantState(t, review(t, s), "ready Fog, ready Sea")

	s.shelves[novels].progress.set(Progress{Running: true})
	if got := review(t, s); strings.Contains(got, "ready") {
		t.Errorf("%s", got)
	}
}

// An empty mount point is no change: the check is kept.
func TestRetireUnmounted(t *testing.T) {
	s, _, backup, log, serve := retiring(t)
	serve()
	remove(t, filepath.Join(backup, "Fog"))
	remove(t, filepath.Join(backup, "Sea"))
	press(t, s, "Fog")

	found, err := s.Review()
	if err != nil || found.Refused == nil || found.Refused.Why != RefusedOther {
		t.Fatalf("%+v, %v", found.Refused, err)
	}
	checks, err := s.backup.store.Checks()
	if err != nil || checks["Fog"].Verdict != model.CheckPassed || len(changesOf(t, log)) != 0 {
		t.Errorf("%+v, %v", checks["Fog"], err)
	}
}

// A book that differs has its library read.
func TestRetireOrdersScan(t *testing.T) {
	s, library, _, _, serve := retiring(t)
	serve()
	var ordered []string
	s.UseRescan(func(name string) { ordered = append(ordered, name) })
	touch(t, filepath.Join(library, checkedBook))
	press(t, s, "Fog")

	if !slices.Equal(ordered, []string{novels}) {
		t.Errorf("%v", ordered)
	}
}

// A library that cannot be written gets no change that would stay planned.
func TestRetireNotWritable(t *testing.T) {
	s, _, _, log, serve := retiring(t)
	serve()
	lib := s.shelves[novels]
	lib.Changes = change.New(log, lib.Marks, apply.New(lib.Folders, apply.ReadOnly), lib.Folders)
	press(t, s, "Fog")

	found, err := s.Review()
	if err != nil || found.Refused == nil || len(changesOf(t, log)) != 0 {
		t.Errorf("%+v, %+v, %v", found.Refused, changesOf(t, log), err)
	}
}

// The next click forgets why the last one did nothing.
func TestRetireForgetsRefusal(t *testing.T) {
	s, _, _, _, serve := retiring(t)
	open := blockFixes(t, s)
	defer open()
	serve()
	s.backup.refused.Store(&Refusal{Name: "Sea", Why: refusedBusy})
	if err := s.AskRetire("Fog", shownFor("Fog")); err != nil {
		t.Fatal(err)
	}

	if found, err := s.Review(); err != nil || found.Refused != nil {
		t.Errorf("%+v, %v", found.Refused, err)
	}
}

// A later read of backup is not answered with what an earlier button did.
func TestReadForgetsRefusal(t *testing.T) {
	s, _, backup, log, serve := retiring(t)
	serve()
	queue := serveChecks(t, s)
	press(t, s, "Fog")
	touch(t, filepath.Join(backup, "Sea/1.mp3"))
	press(t, s, "Sea")
	if found, err := s.Review(); err != nil || found.Refused == nil {
		t.Fatalf("not refused: %v", err)
	}

	done := changesOf(t, log)
	if _, err := s.shelves[novels].Changes.Undo(done[0].ID); err != nil {
		t.Fatal(err)
	}
	review(t, s)
	idle(t, queue, askRead)
	if found, err := s.Review(); err != nil || found.Refused != nil {
		t.Errorf("%+v, %v", found.Refused, err)
	}
}

// A scan that ends well takes the reason of a failed one away; a stopped one
// gives none.
func TestScanNotesFailure(t *testing.T) {
	s, _, _, _, _ := retiring(t)
	s.backup.failed.Store(&scanFailure{why: "gone"})
	readOriginals(t, s, 0)
	if got := s.backup.failed.Load(); got != nil {
		t.Errorf("after a good scan: %+v", got)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err := s.ScanOriginals(stopped); err == nil {
		t.Fatal("not stopped")
	}
	if got := s.backup.failed.Load(); got != nil {
		t.Errorf("after a stopped scan: %+v", got)
	}
}

// The lasting mark of backup is no original: nothing lists or matches it.
func TestBackupMarkNotListed(t *testing.T) {
	s, _, backup, _, serve := retiring(t)
	serve()
	press(t, s, "Fog")
	press(t, s, "Sea")
	if _, err := os.Stat(filepath.Join(backup, model.OwnPrefix+"backup")); err != nil {
		t.Fatal(err)
	}

	if err := s.readJob(context.Background()); err != nil {
		t.Fatal(err)
	}
	found, err := s.Originals()
	if err != nil || len(found) != 0 {
		t.Errorf("%q, %v", toldMatches(found), err)
	}
}

// Where backup lies is asked before anything is read or stored, and each time:
// a disk that was only missing says nothing about the next time.
func TestRetireApart(t *testing.T) {
	s, _, backup, log, serve := retiring(t)
	serve()
	tree, wrong := testkit.Tree(t, backup), errors.New("backup lies in library")
	s.AskApart(func() error { return wrong })
	press(t, s, "Fog")
	if got := changesOf(t, log); len(got) != 0 || !maps.Equal(testkit.Tree(t, backup), tree) {
		t.Errorf("a change stays planned: %+v", got)
	}

	asked := 0
	s.AskApart(func() error { asked++; return nil })
	press(t, s, "Fog")
	if got := changesOf(t, log); len(got) != 1 || got[0].State != model.StateApplied || asked != 2 {
		t.Errorf("%+v, asked %d times", got, asked)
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
