package albumcare_test

import (
	"context"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

// cuttable serves a queue until cut is called, which ends the program; over
// returns once that happened and nothing runs any more.
func cuttable(t *testing.T, queue *jobs.Queue) (cut, over func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() { cancel(); <-done })
	return cancel, func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(editWait):
			t.Fatal("the program does not end")
		}
	}
}

// cutAt ends the program while the n-th change is at its first step.
func (w world) cutAt(n int, cut func()) {
	seen := 0
	w.changes.Guard(func(model.Change) error {
		if seen++; seen == n {
			cut()
		}
		return nil
	})
}

func (w world) applied(t *testing.T) int {
	t.Helper()
	return w.count(t, "changes WHERE state = 'applied' AND run > 0")
}

// started is the program as it starts again: nothing but what the database
// holds.
type started struct {
	library               suite
	edits, runs, measures *jobs.Queue
}

func (w world) started(t *testing.T) started {
	t.Helper()
	journal := repos.NewJobs(w.db)
	out := started{edits: jobs.New(), runs: jobs.New(), measures: jobs.New()}
	out.runs.Keep("runs", journal)
	out.measures.Keep("measures", journal)

	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/[$year] $album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	out.library = suiteOf(w.albums, repos.NewMark(w.db), w.folders, rules)
	out.library.UseChanges(w.changes, out.edits)
	out.library.UseRuns(repos.NewChanges(w.db), out.runs)
	out.library.UseMeter(deaf{Meter: meter(t)}, -18, plan.TagRules{}, out.measures)
	return out
}

func meter(t *testing.T) albumcare.Meter {
	t.Helper()
	out, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	return out
}

func restored(t *testing.T, queues ...*jobs.Queue) {
	t.Helper()
	for _, queue := range queues {
		if err := queue.Restore(); err != nil {
			t.Fatal(err)
		}
	}
}

// A writing of loudness that the end of the program cuts goes on: the album
// written is not written again, and the run keeps its number and counts both.
func TestLoudWriteOutlivesRestart(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}, "Ann/Sea": {"1.flac"}})
	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)

	runs := jobs.New()
	runs.Keep("runs", repos.NewJobs(w.db))
	w.library.UseRuns(repos.NewChanges(w.db), runs)
	cut, over := cuttable(t, runs)
	w.cutAt(1, cut)
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	number := w.library.Many().Run
	over()
	if got := w.applied(t); got != 1 {
		t.Fatalf("%d written before the end", got)
	}

	w.changes.Guard(func(model.Change) error { return nil })
	again := w.started(t)
	restored(t, again.runs, again.measures)
	drain(t, again.runs)
	got := again.library.Many()
	if got.Run != number || got.Done != 2 || got.Total != 2 || len(got.Skipped) != 0 {
		t.Errorf("run %d: %+v", number, got)
	}
	if n := w.applied(t); n != 2 {
		t.Errorf("%d changes", n)
	}
	if n := w.count(t, "jobs"); n != 0 {
		t.Errorf("%d jobs left", n)
	}
}

// A measuring that was asked for is done after a restart, and a run of tags
// taken back half is taken back to the end.
func TestMeasureOutlivesRestart(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}})
	first := w.started(t)
	cuttable(t, first.edits)
	held(t, first.measures, func() error { return first.library.AskLoudness([]string{"Ann/Fog"}) })

	again := w.started(t)
	restored(t, again.runs, again.measures)
	drain(t, again.measures)
	got := again.library.LoudStatus()
	if got.Err != nil || got.Done != 1 || got.Count(albumcare.LoudReady) != 1 {
		t.Errorf("%+v", got)
	}
}

// Writing tags of many albums, and taking the run back, both cut in the middle,
// go on after a restart.
func TestTagRunOutlivesRestart(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}, "Ann/Sea": {"1.flac"}})
	if err := w.library.Pick([]string{"Ann/Fog", "Ann/Sea"}, library.PickAlbums); err != nil {
		t.Fatal(err)
	}
	runs := jobs.New()
	runs.Keep("runs", repos.NewJobs(w.db))
	w.library.UseRuns(repos.NewChanges(w.db), runs)
	cut, over := cuttable(t, runs)
	want := library.Wanted{Album: map[string]string{}, New: library.Field{Name: "MOOD", Value: "calm"}}
	if err := w.library.AskMany(want, nil); err != nil {
		t.Fatal(err)
	}
	w.cutAt(1, cut)
	if err := w.library.AskRun(w.runDone(t, albumcare.StagePlanned).ID); err != nil {
		t.Fatal(err)
	}
	number := w.library.Many().Run
	over()

	w.changes.Guard(func(model.Change) error { return nil })
	again := w.started(t)
	restored(t, again.runs)
	drain(t, again.runs)
	got := again.library.Many()
	if got.Done != 2 || got.Total != 2 || got.Run != number {
		t.Errorf("written: %+v", got)
	}

	// The program ends before the taking back has begun; one change is undone
	// already, as after an end in the middle.
	back := w.started(t)
	held(t, back.runs, func() error { return back.library.AskBack(number) })
	stand, err := repos.NewChanges(w.db).OfRun(number)
	if err != nil || len(stand) != 2 {
		t.Fatal(stand, err)
	}
	if _, err := w.changes.Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}

	last := w.started(t)
	restored(t, last.runs)
	drain(t, last.runs)
	if got := last.library.Many(); got.Done != 2 || got.Total != 2 || got.Purpose != albumcare.ForBack {
		t.Errorf("taken back: %+v", got)
	}
	if n := w.applied(t); n != 0 {
		t.Errorf("%d changes stand", n)
	}
}

// A disc taken back before the restart is not told as written (the run that
// goes on leaves the album as it is).
func TestLoudUndoneDisc(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1")

	runs := jobs.New()
	runs.Keep("runs", repos.NewJobs(w.db))
	w.library.UseRuns(repos.NewChanges(w.db), runs)
	cut, over := cuttable(t, runs)
	w.cutAt(1, cut)
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	number := w.library.Many().Run
	over()
	w.changes.Guard(func(model.Change) error { return nil })
	made, err := w.changes.OfRun(number)
	if err != nil || len(made) != 2 {
		t.Fatal(made, err)
	}
	if _, err := w.changes.Undo(made[0].ID); err != nil {
		t.Fatal(err)
	}

	again := w.started(t)
	restored(t, again.runs, again.measures)
	drain(t, again.runs)
	for _, album := range again.library.LoudStatus().Albums {
		if undone := album.Folder == made[0].Folder; (album.State == albumcare.LoudWritten) == undone {
			t.Errorf("%s, taken back %v: %s", album.Folder, undone, album.State)
		}
	}
}

// The repair may end after the runs came back: what still stands is asked when
// the run begins, else one disc of an album would stay as it is.
func TestBackAfterLateRepair(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)
	back := w.started(t)
	held(t, back.runs, func() error { return back.library.AskBack(1) })
	stand, err := repos.NewChanges(w.db).OfRun(1)
	if err != nil || len(stand) != 2 {
		t.Fatal(stand, err)
	}

	last := w.started(t)
	restored(t, last.runs)
	// As the repair does with an undo that a crash cut short.
	if _, err := w.changes.Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}
	drain(t, last.runs)
	if got := last.library.Many(); got.Done != 1 || len(got.Skipped) != 0 {
		t.Errorf("taken back: %+v", got)
	}
	if n := w.applied(t); n != 0 {
		t.Errorf("%d changes stand", n)
	}
}
