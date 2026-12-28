package albumcare_test

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// seven are seven albums, the fifth of them on two discs, all picked and ready
// to get a MOOD.
func seven(t *testing.T) (world, []string) {
	t.Helper()
	w := editable(t)
	folders := []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E/CD1", "Ann/E/CD2", "Ann/F", "Ann/G"}
	for _, folder := range folders {
		w.audio(t, folder+"/1.flac", model.Tags{"ALBUM": {folder}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	}
	w.scan(t, library.Result{Albums: len(folders), Read: len(folders)})
	if err := w.library.Pick(folders, library.PickAlbums); err != nil {
		t.Fatal(err)
	}
	return w, folders
}

// runs gives the world a queue of runs that survives the end of the program.
func (w world) runs(t *testing.T) *jobs.Queue {
	t.Helper()
	queue := jobs.New()
	queue.Keep("runs", repos.NewJobs(w.db))
	w.library.UseRuns(repos.NewChanges(w.db), queue)
	return queue
}

func (w world) wishMood(t *testing.T) albumcare.Many {
	t.Helper()
	want := library.Wanted{Album: map[string]string{}, New: library.Field{Name: "MOOD", Value: "calm"}}
	if err := w.library.AskMany(want, nil); err != nil {
		t.Fatal(err)
	}
	return w.runDone(t, albumcare.StagePlanned)
}

// moody are the folders whose track has the MOOD.
func (w world) moody(t *testing.T, folders []string) (out []string) {
	t.Helper()
	for _, folder := range folders {
		if len(w.tagsAt(t, folder+"/1.flac")["MOOD"]) > 0 {
			out = append(out, folder)
		}
	}
	return out
}

func links(tried []albumcare.Tried) (out []string) {
	for _, one := range tried {
		out = append(out, one.Link())
	}
	return out
}

// A sample writes the first five albums, discs together; the rest is a run of
// its own, also after the sample was taken back.
func TestSampleAndRest(t *testing.T) {
	w, folders := seven(t)
	served := w.runs(t)
	cuttable(t, served)
	preview := w.wishMood(t)
	if !preview.CanSample {
		t.Fatal("no sample offered")
	}

	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	// A second click writes nothing more.
	if err := w.library.AskSample(preview.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Error("twice:", err)
	}
	trial := w.runDone(t, albumcare.StageDone)
	five := folders[:6]
	if got := w.moody(t, folders); !slices.Equal(got, five) {
		t.Fatal("written:", got)
	}
	if want := []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E/CD1"}; !slices.Equal(links(trial.Tried), want) {
		t.Error("tried:", links(trial.Tried))
	}
	if trial.Done != 5 || trial.Total != 5 || trial.Remaining.Albums != 2 {
		t.Fatalf("%+v", trial)
	}

	if err := w.library.AskBack(trial.Run); err != nil {
		t.Fatal(err)
	}
	back := w.runDone(t, albumcare.StageDone)
	if got := w.moody(t, folders); len(got) != 0 || back.Remaining != trial.Remaining {
		t.Fatalf("taken back: %v, left %+v", got, back.Remaining)
	}

	w.writeTheRest(t, folders, trial)
}

// writeTheRest writes what the sample left, once: not for an outdated page, not
// twice.
func (w world) writeTheRest(t *testing.T, folders []string, trial albumcare.Many) {
	t.Helper()
	if err := w.library.AskRest(trial.Remaining.ID + 1); !errors.Is(err, library.ErrNoEdit) {
		t.Error("an outdated page:", err)
	}
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskRest(trial.Remaining.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Error("twice:", err)
	}
	rest := w.runDone(t, albumcare.StageDone)
	if got := w.moody(t, folders); !slices.Equal(got, folders[6:]) {
		t.Error("the rest:", got)
	}
	if rest.Run == trial.Run || rest.Total != 2 || rest.Done != 2 || len(rest.Tried) != 0 || rest.Remaining.Albums != 0 {
		t.Errorf("%+v", rest)
	}
}

// The rest is as previewed: an album changed since is left, and another
// preview takes its place.
func TestRestAsShown(t *testing.T) {
	w, _ := seven(t)
	cuttable(t, w.runs(t))
	preview := w.wishMood(t)
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	trial := w.runDone(t, albumcare.StageDone)

	w.audio(t, "Ann/G/2.flac", model.Tags{"ALBUM": {"Ann/G"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Two"}})
	w.scan(t, library.Result{Albums: 8, Read: 1})
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	rest := w.runDone(t, albumcare.StageDone)
	if rest.Done != 1 || len(rest.Skipped) != 1 || rest.Skipped[0].Folder != "Ann/G" {
		t.Errorf("%+v", rest)
	}

	preview = w.wishMood(t)
	if err := w.library.AskSample(preview.ID); !errors.Is(err, library.ErrNoEdit) {
		t.Error("one album is too few for a sample:", err)
	}
	if got := w.library.Many(); got.CanSample || got.Remaining.Albums != 0 {
		t.Errorf("%+v", got)
	}
}

// A merge of spellings is tried as tags are.
func TestSampleMerge(t *testing.T) {
	w, _ := seven(t)
	for _, folder := range []string{"Ann/H", "Ann/I"} {
		w.audio(t, folder+"/1.flac", model.Tags{"ALBUM": {folder}, "ALBUMARTIST": {"ANN"}, "TITLE": {"One"}})
	}
	w.scan(t, library.Result{Albums: 10, Read: 2})
	cuttable(t, w.runs(t))
	if err := w.library.AskMerge(model.NameArtist, []string{"Ann", "ANN"}, "ann"); err != nil {
		t.Fatal(err)
	}
	preview := w.runDone(t, albumcare.StagePlanned)
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	trial := w.runDone(t, albumcare.StageDone)
	if trial.Purpose != albumcare.ForNames || trial.Done != 5 || trial.Remaining.Albums != preview.Changed-5 {
		t.Fatalf("%+v", trial)
	}
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	w.runDone(t, albumcare.StageDone)
	for _, folder := range []string{"Ann/A", "Ann/I"} {
		if got := w.tagsAt(t, folder+"/1.flac")["ALBUMARTIST"]; !slices.Equal(got, []string{"ann"}) {
			t.Error(folder, got)
		}
	}
}

// A sample that the end of the program cuts goes on under its number; the rest
// is forgotten, and nothing tells of it.
func TestSampleOutlivesRestart(t *testing.T) {
	w, folders := seven(t)
	cut, over := cuttable(t, w.runs(t))
	preview := w.wishMood(t)
	w.cutAt(1, cut)
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	number := w.library.Many().Run
	over()

	w.changes.Guard(func(model.Change) error { return nil })
	again := w.started(t)
	restored(t, again.runs)
	drain(t, again.runs)
	got := again.library.Many()
	if got.Run != number || got.Done != 5 || got.Total != 5 || len(got.Tried) != 5 || got.Remaining.Albums != 0 {
		t.Errorf("run %d: %+v", number, got)
	}
	if moody := w.moody(t, folders); !slices.Equal(moody, folders[:6]) {
		t.Error("written:", moody)
	}
}

// Loudness is tried on five albums, the others written after.
func TestSampleLoudness(t *testing.T) {
	albums := map[string][]string{}
	for _, folder := range []string{"Ann/A", "Ann/B", "Ann/C", "Ann/D", "Ann/E", "Ann/F", "Ann/G"} {
		albums[folder] = []string{"1.flac"}
	}
	w := loudEditing(t, deaf{}, albums)
	queue := w.runs(t)
	cuttable(t, queue)
	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	if !w.library.CanLoudSample() {
		t.Fatal("no sample offered")
	}
	if err := w.library.AskLoudSample(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	trial := w.runDone(t, albumcare.StageDone)
	// A second click does not try the next ones.
	if err := w.library.AskLoudSample(); !errors.Is(err, library.ErrNoEdit) {
		t.Error("twice:", err)
	}
	if trial.Done != 5 || trial.Remaining.Albums != 2 || len(trial.Tried) != 5 || w.library.CanLoudSample() {
		t.Fatalf("%+v", trial)
	}
	if n := w.library.LoudStatus().Count(albumcare.LoudReady); n != 2 {
		t.Fatal("ready:", n)
	}

	w.loudRest(t, queue, trial)
}

// backWhileRestAsked takes the sample back and asks for the rest meanwhile: it
// is refused, and the loudness page counts as before.
func (w world) backWhileRestAsked(t *testing.T, queue *jobs.Queue, trial albumcare.Many) {
	t.Helper()
	before := w.library.LoudStatus()
	on := make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(context.Context) error { <-on; return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskBack(trial.Run); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskRest(trial.Remaining.ID); !errors.Is(err, albumcare.ErrBusy) {
		t.Error("while taken back:", err)
	}
	if now := w.library.LoudStatus(); now.Done != before.Done || now.Total != before.Total {
		t.Errorf("counts %d/%d, were %d/%d", now.Done, now.Total, before.Done, before.Total)
	}
	close(on)
	w.runDone(t, albumcare.StageDone)
}

// loudRest takes the sample back and writes the others.
func (w world) loudRest(t *testing.T, queue *jobs.Queue, trial albumcare.Many) {
	t.Helper()
	w.backWhileRestAsked(t, queue, trial)
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	rest := w.runDone(t, albumcare.StageDone)
	if rest.Done != 2 || rest.Run == trial.Run || w.applied(t) != 2 {
		t.Errorf("%+v, %d changes", rest, w.applied(t))
	}
	if run := w.library.LoudStatus(); run.Done != 2 || run.Total != 2 || run.Count(albumcare.LoudReady) != 0 {
		t.Errorf("%+v", run)
	}
}

// tryable is the collection whose sample may go alone: its sixth album shares
// the artist's folder with the fifth, which the rules spell anew.
func tryable(t *testing.T) *trip {
	t.Helper()
	w := collection(t)
	if err := os.RemoveAll(w.path("ann/rain")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.library.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	return w
}

// A move is tried on five albums; while the sample is stopped, what is left of
// it goes first.
func TestSampleMove(t *testing.T) {
	w := tryable(t)
	preview := w.preview(t)
	if !preview.CanSample {
		t.Fatal("moves:", len(preview.Moves))
	}
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	trial := w.stage(t, albumcare.StageDone)
	if trial.Done != 5 || len(trial.Tried) != 5 || trial.Remaining.Albums != len(preview.Moves)-5 {
		t.Fatalf("%d moves: %+v", len(preview.Moves), trial)
	}
	for i, one := range trial.Tried {
		if one.Link() != preview.Moves[i].To {
			t.Errorf("link %q, moved to %q", one.Link(), preview.Moves[i].To)
		}
	}

	w.back(t, trial.Run)
	if err := w.library.AskRest(trial.Remaining.ID); err != nil {
		t.Fatal(err)
	}
	rest := w.stage(t, albumcare.StageDone)
	if rest.Run == trial.Run || rest.Done != len(preview.Moves)-5 || len(rest.Skipped) != 0 {
		t.Errorf("%+v", rest)
	}
}

// A crash in the middle of a sample of a move leaves what is left of the five
// to go on with, no more.
func TestSampleMoveCrash(t *testing.T) {
	w := tryable(t)
	died := make(chan struct{})
	w.step = func(n int) {
		if n == 2 {
			close(died)
			runtime.Goexit()
		}
	}
	preview := w.preview(t)
	if err := w.library.AskSample(preview.ID); err != nil {
		t.Fatal(err)
	}
	<-died
	w.step = nil
	w.start(t)

	left, err := w.library.Unfinished()
	if err != nil {
		t.Fatal(err)
	}
	if left.Waiting == 0 || left.Waiting+left.Done+len(left.Skipped) != 5 {
		t.Fatalf("%+v", left)
	}
	if got := w.library.Many(); got.Remaining.Albums != 0 || len(got.Tried) != 0 {
		t.Errorf("%+v", got)
	}
}
