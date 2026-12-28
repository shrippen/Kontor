package albumcare_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// stalled is ffmpeg at work until the program ends.
type stalled struct {
	began chan struct{}
	once  *sync.Once
}

func (s stalled) Measure(ctx context.Context, _ string) (model.Loudness, error) {
	s.once.Do(func() { close(s.began) })
	<-ctx.Done()
	return model.Loudness{}, ctx.Err()
}

// A measuring the end of the program cuts is kept and done after the restart.
func TestMeasureCutGoesOn(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}})
	first := w.started(t)
	meter := stalled{began: make(chan struct{}), once: new(sync.Once)}
	first.library.UseMeter(meter, -18, plan.TagRules{}, first.measures)
	cuttable(t, first.edits)
	cut, over := cuttable(t, first.measures)
	if err := first.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	<-meter.began
	cut()
	over()
	if n := w.count(t, "jobs"); n != 1 {
		t.Fatalf("%d jobs kept", n)
	}

	again := w.started(t)
	restored(t, again.measures)
	drain(t, again.measures)
	if got := again.library.LoudStatus(); got.Count(albumcare.LoudReady) != 1 {
		t.Errorf("%+v", got)
	}
	if n := w.count(t, "jobs"); n != 0 {
		t.Errorf("%d jobs left", n)
	}
}

// A run of tags does not write anew what the owner took back before the
// program was back.
func TestTagRunLeavesUndone(t *testing.T) {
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
	stand, err := repos.NewChanges(w.db).OfRun(number)
	if err != nil || len(stand) != 1 {
		t.Fatal(stand, err)
	}
	if _, err := w.changes.Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}

	again := w.started(t)
	restored(t, again.runs)
	drain(t, again.runs)
	if got := again.library.Many(); got.Done != 2 || len(got.Skipped) != 0 {
		t.Errorf("%+v", got)
	}
	after, err := repos.NewChanges(w.db).OfRun(number)
	if err != nil || len(after) != 1 || after[0].Folder == stand[0].Folder {
		t.Errorf("standing: %+v %v", after, err)
	}
}

// discsWritten asks for the loudness of an album on two discs to be written,
// and ends the program while the first is at its first step; second is what the
// second one is told.
func discsWritten(t *testing.T, second error) world {
	t.Helper()
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog/CD1": {"1.flac"}, "Ann/Fog/CD2": {"1.flac"}})
	// One album: the discs share its name.
	for _, disc := range []string{"CD1", "CD2"} {
		if err := taglib.WriteTags(w.path("Ann/Fog/"+disc+"/1.flac"), model.Tags{"ALBUM": {"Fog"}}, 0); err != nil {
			t.Fatal(err)
		}
	}
	w.scan(t, library.Result{Albums: 2, Read: 2})
	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)

	runs := jobs.New()
	runs.Keep("runs", repos.NewJobs(w.db))
	w.library.UseRuns(repos.NewChanges(w.db), runs)
	cut, over := cuttable(t, runs)
	n := 0
	w.changes.Guard(func(model.Change) error {
		if n++; n == 1 {
			cut()
			return nil
		}
		if n == 2 {
			return second
		}
		return nil
	})
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	over()
	w.changes.Guard(func(model.Change) error { return nil })
	return w
}

func (w world) resumedRuns(t *testing.T) {
	t.Helper()
	again := w.started(t)
	restored(t, again.runs)
	drain(t, again.runs)
}

// A disc the owner took back is not written again.
func TestLoudWriteLeavesUndone(t *testing.T) {
	w := discsWritten(t, nil)
	if n := w.applied(t); n != 2 {
		t.Fatalf("%d written", n)
	}
	stand, err := repos.NewChanges(w.db).OfRun(1)
	if err != nil || len(stand) != 2 {
		t.Fatal(stand, err)
	}
	if _, err := w.changes.Undo(stand[1].ID); err != nil {
		t.Fatal(err)
	}
	w.resumedRuns(t)
	if n := w.applied(t); n != 1 {
		t.Errorf("%d changes stand", n)
	}
}

// Discs that share a value stay all or none: with one taken back, here by the
// run itself, the others are not written.
func TestDiscsNotHalfWritten(t *testing.T) {
	w := discsWritten(t, errors.New("no"))
	if n := w.applied(t); n != 0 {
		t.Fatalf("%d written", n)
	}
	w.resumedRuns(t)
	if n := w.applied(t); n != 0 {
		t.Errorf("%d changes stand", n)
	}
}
