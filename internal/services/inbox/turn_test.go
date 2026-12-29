package inbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// Every folder that is Kontor's turn stops being it after enough passes: the
// search goes weekly, the import is made or refused.
func TestWorkingEnds(t *testing.T) {
	w := newWait(t, "preview/New", "prepare/New", "prepare/Moved", "auto/New", "auto/Sure")
	served(t, w.Service)
	start := time.Now().Add(time.Hour)
	pass := func(now time.Time) {
		t.Helper()
		// An empty library that was not adopted refuses the import.
		if err := w.Pass(context.Background(), now, AlsoImport); err != nil && !errors.Is(err, change.ErrNewLibrary) {
			t.Fatal(err)
		}
	}
	working := func() (out []string) {
		t.Helper()
		found, err := w.Results()
		must(t, err)
		for _, r := range found {
			if r.Stage() == model.StageWorking {
				out = append(out, r.Folder)
			}
		}
		return out
	}

	pass(start)
	moved, sure := w.row(t, "prepare/Moved"), w.row(t, "auto/Sure")
	moved.Tries = unsearched
	sure.Candidates = []model.Candidate{{ReleaseID: ferry, Match: 99}}
	must(t, w.matches.Set(moved))
	must(t, w.matches.Set(sure))
	if len(working()) == 0 {
		t.Fatal("nothing to leave")
	}
	for round := 1; round <= 10; round++ {
		pass(start.Add(time.Duration(round) * 8 * 24 * time.Hour))
	}
	if left := working(); len(left) != 0 {
		t.Errorf("still Kontor's turn: %q", left)
	}
}

// A sound nobody could be asked about is asked again each hour, without end: the
// folder does not wait for that.
func TestUnheardIsYours(t *testing.T) {
	w, e := newEars(t)
	served(t, w.Service)
	e.err = errors.New("down")
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/Mute/01.flac"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "TITLE": {"One"}})
	w.pass(t, time.Now().Add(time.Hour))

	found, err := w.Results()
	must(t, err)
	if len(found) != 1 || !found[0].Unheard || found[0].Stage() != model.StageYours {
		t.Errorf("%+v", found)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Whatever keeps the library from being written is the whole library's: it is told,
// the sure album is the owner's, and prepare is searched all the same.
func TestPassUnwritable(t *testing.T) {
	for _, root := range []model.Root{model.RootLibrary, model.RootTrash} {
		t.Run(string(root), func(t *testing.T) {
			testkit.AsUser(t, func(t *testing.T) {
				w := newWait(t, "auto/Sure")
				served(t, w.Service)
				testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], "Ann/Fog/01.flac"), model.Tags{"TITLE": {"One"}})
				must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
				w.sure(t, "auto/Sure")
				testkit.Album(t, w.folders, "prepare/New", ".flac", 1)

				dir := w.folders[root]
				t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
				must(t, os.Chmod(dir, 0o555))
				err := w.Pass(context.Background(), time.Now().Add(2*time.Hour), AlsoImport)
				if why, _ := w.Refused(); err == nil || why == "" {
					t.Errorf("not told: %v, %q", err, why)
				}
				if w.row(t, "prepare/New").Folder == "" {
					t.Error("prepare was not searched")
				}
				if got := w.stage(t, "auto/Sure"); got != model.StageYours {
					t.Errorf("the sure album: %s", got)
				}
			})
		})
	}
}

// A preview the owner asks for looks again at a library that was refused.
func TestPreviewLiftsRefusal(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	w.refuse(errors.New("permission denied"))
	must(t, w.takeAsked(context.Background(), ask{kind: askPreview, folder: "preview/Fog", wish: wish{previewWish: previewWish{Release: foggy}}}))
	if why, _ := w.Refused(); why != "" {
		t.Errorf("still told: %q", why)
	}
}

// A pass that is cancelled ends, and says nothing of the library or the inbox.
func TestPassCancelled(t *testing.T) {
	w := newWait(t, "auto/Sure")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := w.Pass(ctx, time.Now().Add(time.Hour), AlsoImport)
	if why, _ := w.Refused(); !errors.Is(err, context.Canceled) || why != "" || w.Stalled() != "" {
		t.Errorf("%v, refused %q, stalled %q", err, why, w.Stalled())
	}
}

// sure makes a row of auto one a pass imports: found once without a match, then
// given one.
func (w *waitWorld) sure(t *testing.T, folder string) {
	t.Helper()
	must(t, w.Pass(context.Background(), time.Now().Add(time.Hour), OnlySearch))
	row := w.row(t, folder)
	row.Candidates = []model.Candidate{{ReleaseID: ferry, Match: 99}}
	must(t, w.matches.Set(row))
}

// stage is whose turn the folder is.
func (w *waitWorld) stage(t *testing.T, folder string) model.Stage {
	t.Helper()
	found, err := w.Results()
	must(t, err)
	for _, r := range found {
		if r.Folder == folder {
			return r.Stage()
		}
	}
	t.Fatalf("no %s", folder)
	return ""
}

// A job that ends while a page is made does not make a healthy import look hung:
// the queue is read before and after the state.
func TestResultsDuringImport(t *testing.T) {
	// The other folders make the page take longer, so the job ends within it.
	const folders, rounds = 30, 200
	w := newWait(t)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { w.queue.Serve(ctx); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped })
	for !w.Writes() {
		time.Sleep(time.Millisecond)
	}
	for i := range folders {
		must(t, w.matches.Set(model.Found{Folder: fmt.Sprintf("preview/%03d", i), Searched: time.Now(), Tries: 1}))
	}
	const last = "preview/last"
	must(t, w.matches.Set(model.Found{Folder: last, Searched: time.Now(), Tries: 1}))
	from := model.Place{Root: model.RootInbox, Rel: last + "/1.flac"}
	id, err := w.log.Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StatePlanned,
		Title: "x", Folder: "Ann/X", Created: time.Now(), Steps: []model.Step{{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "1.flac"}}}})
	must(t, err)

	for round := range rounds {
		must(t, w.log.SetState(id, model.StateRunning, ""))
		end, done := make(chan struct{}), make(chan struct{})
		job := func(context.Context) error {
			defer close(done)
			<-end
			return w.log.SetState(id, model.StatePlanned, "")
		}
		must(t, w.queue.Add(jobs.Job{Kind: askStore, Key: last, Run: job}))
		go func() {
			time.Sleep(time.Duration(round%40) * 100 * time.Microsecond)
			close(end)
		}()

		found, err := w.Results()
		must(t, err)
		for _, r := range found {
			if r.Folder == last && r.Import == model.StateRunning && !r.Queued && !r.Importing {
				t.Fatalf("round %d: running with nobody at it", round)
			}
		}
		<-done
		for w.queue.Busy(askStore, last) {
			time.Sleep(time.Millisecond)
		}
	}
}

// The look at the library at the end of a pass is for the page alone: it waits for
// no other writer, and what was known stays.
func TestPassBesideAWriter(t *testing.T) {
	for _, c := range []struct{ name, known string }{{"a preview", ""}, {"a refusal", "kept"}} {
		t.Run(c.name, func(t *testing.T) {
			w := newWait(t, "preview/Old")
			start := time.Now().Add(time.Hour)
			pass := func(now time.Time) {
				t.Helper()
				must(t, w.Pass(context.Background(), now, OnlySearch))
			}
			pass(start)
			if c.known != "" {
				w.refuse(errors.New(c.known))
			} else {
				w.planned(t, "preview/Old", time.Now())
			}

			unlock, err := apply.New(w.folders, apply.Writable).Lock()
			must(t, err)
			release := sync.OnceFunc(unlock)
			defer release()
			done := make(chan error, 2)
			go func() {
				done <- w.Pass(context.Background(), start, AlsoImport)
				testkit.Album(t, w.folders, "preview/New", ".flac", 1)
				done <- w.Pass(context.Background(), start.Add(time.Hour), AlsoImport)
			}()
			for range 2 {
				select {
				case err := <-done:
					must(t, err)
				case <-time.After(2 * time.Minute): // a slow disk, not the lock
					release()
					<-done
					t.Fatal("a pass waits for the other writer")
				}
			}

			if w.row(t, "preview/New").Folder == "" {
				t.Error("the new album was not searched")
			}
			if why, _ := w.Refused(); why != c.known {
				t.Errorf("refused %q, want %q", why, c.known)
			}
		})
	}
}

// A preview job has the library looked at, so its preview is ready at once.
func TestPreviewJobLooks(t *testing.T) {
	w, _ := newEars(t)
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { w.queue.Serve(ctx); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped })
	for !w.Writes() {
		time.Sleep(time.Millisecond)
	}
	const folder = "preview/Ferry"
	w.files(t, folder, 2, func(i int) model.Tags {
		return model.Tags{"TITLE": {[]string{"Harbour", "Open Sea"}[i-1]}, "TRACKNUMBER": {fmt.Sprint(i)}}
	})
	w.pass(t, time.Now().Add(time.Minute))
	row := w.row(t, folder)
	row.Searched = time.Now().Add(-time.Minute) // else the preview is older than the search
	must(t, w.matches.Set(row))

	must(t, w.AskPreview(folder, ferry, prepare.PreviewAdd, ""))
	for w.computing(folder) {
		time.Sleep(time.Millisecond)
	}
	if got := w.stage(t, folder); got != model.StageReady {
		t.Errorf("%s, problem %q", got, w.row(t, folder).Problem)
	}
}

// Told to stop while it imports, a pass begins no further album.
func TestPassStopsImporting(t *testing.T) {
	const sea = "33333333-2222-3333-4444-555555555555"
	w := newWait(t)
	w.answers = map[string]string{}
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	for folder, album := range map[string]struct{ name, id string }{"auto/One": {"Fog", foggy}, "auto/Two": {"Sea", sea}} {
		w.answers["/release/"+album.id] = `{"id":"` + album.id + `","title":"` + album.name + `","date":"2001",` + byAnn + `,"media":[` + disc("1", "One") + `]}`
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, "01.flac"), model.Tags{"ALBUM": {album.name}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
		w.sure(t, folder)
		row := w.row(t, folder)
		row.Candidates = []model.Candidate{{ReleaseID: album.id, Match: 99}}
		must(t, w.matches.Set(row))
	}
	// The answers are kept, as a search that scores both keeps them: the
	// import asks nobody who could hear the stop. Anew: sure kept an empty one.
	w.answers["/release"] = `{"releases":[{"id":"` + foggy + `"},{"id":"` + sea + `"}]}`
	_, _, err := w.prep.Look(context.Background(), "auto/One", "", nil, prepare.AskAnew)
	must(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	imports := 0
	w.changes.OnApplied(func([]string) {
		imports++
		cancel()
	})

	err = w.Pass(ctx, time.Now().Add(time.Hour), AlsoImport)
	if !errors.Is(err, context.Canceled) || imports != 1 {
		t.Errorf("%d imports, %v", imports, err)
	}
}
