package albumcare_test

import (
	"errors"
	"slices"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
)

// atChange has act decide over the n-th change that is to be carried out.
func (w world) atChange(n int, act func() error) {
	seen := 0
	w.changes.Guard(func(model.Change) error {
		if seen++; seen != n {
			return nil
		}
		return act()
	})
}

// Albums of a sample that was not finished were not tried: they wait with the
// rest, and only those tried are named.
func TestSampleStoppedRest(t *testing.T) {
	for name, one := range map[string]struct {
		at         int
		unwritable bool
		tried      []string
		left       int
	}{
		"stopped at the second": {at: 2, tried: []string{"Ann/A", "Ann/B"}, left: 5},
		// An album begun is named, and what it lacks waits.
		"between two discs":   {at: 5, tried: []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E/CD1"}, left: 3},
		"nothing writes":      {at: 2, unwritable: true, tried: []string{"Ann/A"}, left: 6},
		"nothing at all does": {at: 1, unwritable: true, left: 7},
	} {
		t.Run(name, func(t *testing.T) {
			w, folders := seven(t)
			cuttable(t, w.runs(t))
			preview := w.wishMood(t)
			w.atChange(one.at, func() error {
				if one.unwritable {
					return apply.ErrReadOnly
				}
				w.library.StopRun()
				return nil
			})
			if err := w.library.AskSample(preview.ID); err != nil {
				t.Fatal(err)
			}
			trial := w.runDone(t, albumcare.StageDone)
			if !slices.Equal(links(trial.Tried), one.tried) || trial.Remaining.Albums != one.left {
				t.Fatalf("tried %v, %d left", links(trial.Tried), trial.Remaining.Albums)
			}

			if err := w.library.AskRest(trial.Remaining.ID); err != nil {
				t.Fatal(err)
			}
			rest := w.runDone(t, albumcare.StageDone)
			if got := w.moody(t, folders); !slices.Equal(got, folders) || len(rest.Skipped) != 0 {
				t.Errorf("written %v, skipped %+v", got, rest.Skipped)
			}
		})
	}
}

// A move stopped in its sample goes on first; then the rest, and each is taken
// back on its own.
func TestSampleMoveStopped(t *testing.T) {
	w := tryable(t)
	before := w.state(t)
	preview := w.preview(t)
	w.step = func(int) {
		if len(w.rows(t, "SELECT id FROM changes")) == 2 {
			w.library.StopRun()
		}
	}
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	trial := w.stage(t, albumcare.StageDone)
	w.step = nil
	if len(trial.Tried) != 2 {
		t.Errorf("tried %v after %d", links(trial.Tried), trial.Done)
	}
	if err := w.library.AskRest(trial.Remaining.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Fatal("before the sample is over:", err)
	}

	w.goOn(t)
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	rest := w.stage(t, albumcare.StageDone)
	if rest.Done != len(preview.Moves)-5 || len(rest.Skipped) != 0 {
		t.Errorf("%+v", rest)
	}
	w.back(t, rest.Run)
	w.back(t, trial.Run)
	differ(t, w.state(t), before)
}

// Loudness left unwritten by a stopped sample stays ready on its page, and is
// neither named as tried nor counted to the rest.
func TestSampleLoudStopped(t *testing.T) {
	w := loudSeven(t)
	cuttable(t, w.runs(t))
	w.loudAll(t)
	w.atChange(2, func() error { w.library.StopRun(); return nil })
	if err := w.library.AskLoudSample(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	trial := w.runDone(t, albumcare.StageDone)
	if len(trial.Tried) != 2 || trial.Remaining.Albums != 2 || w.library.LoudStatus().Count(albumcare.LoudReady) != 5 {
		t.Errorf("tried %v, %d left, %d ready", links(trial.Tried), trial.Remaining.Albums, w.library.LoudStatus().Count(albumcare.LoudReady))
	}
}

func loudSeven(t *testing.T) world {
	t.Helper()
	albums := map[string][]string{}
	for _, folder := range []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E", "Ann/F", "Ann/G"} {
		albums[folder] = []string{"1.flac"}
	}
	return loudEditing(t, deaf{}, albums)
}

func (w world) loudAll(t *testing.T) {
	t.Helper()
	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
}

// Measuring and writing loudness leave the rest of another sample alone, and
// none of loudness is tried beside it.
func TestLoudKeepsOtherRest(t *testing.T) {
	w := loudSeven(t)
	cuttable(t, w.runs(t))
	folders := []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E", "Ann/F", "Ann/G"}
	if err := w.library.Pick(folders, library.PickAlbums); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskSample(w.wishMood(t).ID); err != nil {
		t.Fatal(err)
	}
	left := w.runDone(t, albumcare.StageDone).Remaining

	w.loudAll(t)
	if got := w.library.Many().Remaining; got != left {
		t.Fatalf("after measuring: %+v", got)
	}
	if err := w.library.AskLoudSample(); w.library.CanLoudSample() || !errors.Is(err, library.ErrNoEdit) {
		t.Error("a second rest:", err)
	}
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	if got := w.runDone(t, albumcare.StageDone).Remaining; got != left {
		t.Errorf("after writing: %+v", got)
	}
}

// So does a run of tasks, such as lyrics beside the tracks.
func TestTasksKeepRest(t *testing.T) {
	w, _ := seven(t)
	cuttable(t, w.runs(t))
	if err := w.library.AskSample(w.wishMood(t).ID); err != nil {
		t.Fatal(err)
	}
	left := w.runDone(t, albumcare.StageDone).Remaining

	task := albumcare.Task{Folder: "Ann/A", Do: func(int64) error { return nil }}
	if err := w.library.AskTasks(albumcare.ForWords, []albumcare.Task{task}); err != nil {
		t.Fatal(err)
	}
	if got := w.runDone(t, albumcare.StageDone).Remaining; got != left || got.Albums == 0 {
		t.Errorf("%+v, were %+v", got, left)
	}
}

// The number of a preview is not that of one before a restart: an old page
// writes nothing.
func TestPreviewAfterRestart(t *testing.T) {
	w, _ := seven(t)
	cuttable(t, w.runs(t))
	old := w.wishMood(t)

	again := w.started(t)
	cuttable(t, again.edits)
	cuttable(t, again.runs)
	w.library = again.library
	now := w.wishMood(t)
	if now.ID == old.ID {
		t.Error("the same number:", now.ID)
	}
	if err := w.library.AskRun(old.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Error("an old page:", err)
	}
}

// spelled are albums under "ann" that the rules want under "Ann".
func spelled(t *testing.T, folders ...string) *trip {
	t.Helper()
	w := travel(t)
	for _, folder := range folders {
		w.audio(t, folder+"/1.flac", tagsOf("Ann", folder, "2001", "1", "1", "One"))
	}
	if _, err := w.library.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	return w
}

// A sample that would leave one folder in two spellings is not offered.
func TestSampleSpelling(t *testing.T) {
	w := spelled(t, "ann/a", "ann/b", "ann/c", "ann/d", "ann/e", "ann/f", "ann/g")
	preview := w.preview(t)
	if len(preview.Moves) != 7 || preview.CanSample {
		t.Errorf("%d moves, sample offered: %v", len(preview.Moves), preview.CanSample)
	}
	if err := w.library.AskSample(preview.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Error(err)
	}
}

// The rest of a move that would do so, its sample taken back, leaves the album
// where it is.
func TestRestSpelling(t *testing.T) {
	w := spelled(t, "ann/a", "ann/b", "ann/c", "ann/d", "ann/e", "new/f")
	preview := w.preview(t)
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	trial := w.stage(t, albumcare.StageDone)
	w.back(t, trial.Run)

	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	rest := w.stage(t, albumcare.StageDone)
	if len(rest.Skipped) != 1 || rest.Skipped[0].Folder != "new/f" || rest.Skipped[0].Why != "spelling" {
		t.Errorf("done %d, skipped %+v", rest.Done, rest.Skipped)
	}
	if left, err := w.library.Unfinished(); err != nil || left.Waiting != 0 {
		t.Errorf("%+v %v", left, err)
	}
}
