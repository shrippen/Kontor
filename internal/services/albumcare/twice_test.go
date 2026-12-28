package albumcare_test

import (
	"context"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// seeded takes the print of a file "7.flac" from its number, so that files of
// one number sound the same.
type seeded struct{}

func (seeded) Raw(_ context.Context, file string) ([]uint32, time.Duration, error) {
	name := filepath.Base(file)
	seed, err := strconv.ParseUint(strings.TrimSuffix(name, filepath.Ext(name)), 10, 64)
	if err != nil {
		return nil, 0, nil // cannot be decoded
	}
	r := rand.New(rand.NewPCG(seed, seed))
	items := make([]uint32, 200)
	for i := range items {
		items[i] = r.Uint32()
	}
	return items, 30 * time.Second, nil
}

// put makes the tracks of these numbers in a folder.
func (w *trip) tracks(t *testing.T, folder, ext string, numbers ...int) {
	t.Helper()
	for _, n := range numbers {
		w.audio(t, path.Join(folder, strconv.Itoa(n)+ext), model.Tags{"ALBUM": {path.Base(folder)}, "ALBUMARTIST": {path.Dir(folder)}, "TITLE": {strconv.Itoa(n)}})
	}
}

func (w *trip) beside(t *testing.T, rel, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.path(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path(rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// heard reads the library and takes the prints.
func (w *trip) heard(t *testing.T) {
	t.Helper()
	if _, err := w.library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.library.UsePrinter(seeded{})
	if _, err := w.library.PrintSound(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (w *trip) twice(t *testing.T) albumcare.Many {
	t.Helper()
	if err := w.library.AskTwice(); err != nil {
		t.Fatal(err)
	}
	now := w.stage(t, albumcare.StagePlanned)
	if now.Err != "" {
		t.Fatal(now.Err)
	}
	return now
}

func (w *trip) remove(t *testing.T, id int64, picks ...albumcare.Pick) albumcare.Many {
	t.Helper()
	if err := w.library.AskRemove(id, picks); err != nil {
		t.Fatal(err)
	}
	return w.stage(t, albumcare.StageDone)
}

func (w *trip) tree(t *testing.T) map[string]string {
	return testkit.Tree(t, w.folders[model.RootLibrary])
}

func (w *trip) has(rel string) bool {
	_, err := os.Stat(w.path(rel))
	return err == nil
}

// The poorer copy of two goes with all beside it, and undo gives it back; an
// album with a title of its own is left alone.
func TestTwiceRemoveAndBack(t *testing.T) {
	w := travel(t)
	w.tracks(t, "Ann/Fog", ".flac", 1, 2)
	w.tracks(t, "Bo/Fog", ".mp3", 1, 2)
	w.tracks(t, "Cy/Mix", ".mp3", 1, 9)
	w.beside(t, "Bo/Fog/1.lrc", "[00:01.00]words\n")
	w.beside(t, "Bo/Fog/Scans/back.txt", "scan")
	w.heard(t)
	before := w.tree(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 || len(now.Unsure) != 0 {
		t.Fatalf("%+v %+v", now.Pairs, now.Unsure)
	}
	pair := now.Pairs[0]
	if pair.Gone.Folders[0] != "Bo/Fog" || pair.Stays.Folders[0] != "Ann/Fog" || pair.Why != checks.ByLossless || !pair.Either {
		t.Fatalf("%+v", pair)
	}
	if pair.Gone.Lyrics != 1 || pair.Stays.Lyrics != 0 || pair.Gone.Others != 2 {
		t.Errorf("alone: %+v", pair.Gone)
	}

	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || len(done.Skipped) != 0 || w.has("Bo/Fog") || !w.has("Ann/Fog/1.flac") {
		t.Fatalf("%+v", done)
	}
	w.back(t, done.Run)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// Of three that are the same, never all go, however the owner picks.
func TestTwiceNeverBoth(t *testing.T) {
	w := travel(t)
	for _, folder := range []string{"Ann/Fog", "Bo/Fog", "Cy/Fog"} {
		w.tracks(t, folder, ".flac", 1, 2)
	}
	w.heard(t)
	now := w.twice(t)
	if len(now.Pairs) != 2 || now.Pairs[0].Why != checks.ByOwner {
		t.Fatalf("%+v", now.Pairs)
	}

	// Bo goes for Ann: then Ann cannot go for Cy, nor Cy for an album that goes.
	for name, picks := range map[string][]albumcare.Pick{
		"kept goes":   {{Pair: 0}, {Pair: 1, Swap: true}},
		"keeper goes": {{Pair: 0, Swap: true}, {Pair: 1}},
	} {
		removals, left, err := w.library.Chosen(now.ID, picks)
		if err != nil || len(removals) != 1 || len(left) != 1 {
			t.Fatalf("%s: %v %v %v", name, removals, left, err)
		}
	}
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0}, albumcare.Pick{Pair: 1})
	if done.Done != 2 || !w.has("Ann/Fog/1.flac") || w.has("Bo/Fog") || w.has("Cy/Fog") {
		t.Errorf("%+v", done)
	}
}

// Right before each change both albums must be as the page showed them.
func TestTwiceChangedSince(t *testing.T) {
	for name, folder := range map[string]string{"stays": "Ann/Fog", "goes": "Bo/Fog"} {
		w := travel(t)
		w.tracks(t, "Ann/Fog", ".flac", 1, 2)
		w.tracks(t, "Bo/Fog", ".mp3", 1, 2)
		w.heard(t)
		now := w.twice(t)
		w.beside(t, folder+"/late.txt", "late")
		before := w.tree(t)

		done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
		if done.Done != 0 || len(done.Skipped) != 1 || !maps.Equal(w.tree(t), before) {
			t.Errorf("%s: %+v", name, done)
		}
		if got := w.count(t, "changes"); got != 0 {
			t.Errorf("%s: %d changes left", name, got)
		}
	}
}

// Discs go together; a bootleg, a title without a fingerprint and an album with
// another inside are told and not proposed.
func TestTwiceDiscsAndBars(t *testing.T) {
	w := travel(t)
	for disc, n := range map[string]int{"Ann/Sea/CD1": 1, "Ann/Sea/CD2": 2} {
		w.audio(t, disc+"/"+strconv.Itoa(n)+".mp3", model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"}, "DISCNUMBER": {strconv.Itoa(n)}, "DISCTOTAL": {"2"}})
	}
	w.tracks(t, "Bo/Sea", ".flac", 1, 2)
	w.audio(t, "Ann/Live/3.mp3", model.Tags{"ALBUM": {"Live"}, "RELEASESTATUS": {"bootleg"}})
	w.tracks(t, "Bo/Live", ".flac", 3)
	w.tracks(t, "Ann/Box", ".mp3", 4)
	w.tracks(t, "Ann/Box/Inside", ".mp3", 6)
	w.tracks(t, "Bo/Box", ".flac", 4)
	w.tracks(t, "Ann/Half", ".mp3", 5)
	w.audio(t, "Ann/Half/x.mp3", model.Tags{"ALBUM": {"Half"}}) // no print of it
	w.tracks(t, "Bo/Half", ".flac", 5, 7)
	w.heard(t)

	now := w.twice(t)
	if len(now.Pairs) != 1 || !slices.Equal(now.Pairs[0].Gone.Folders, []string{"Ann/Sea/CD1", "Ann/Sea/CD2"}) {
		t.Fatalf("%+v", now.Pairs)
	}
	bars := map[string]checks.Bar{}
	for _, one := range now.Unsure {
		bars[one.Folder] = one.Why
	}
	want := map[string]checks.Bar{"Ann/Live": checks.BarBootleg, "Ann/Box": checks.BarNested, "Ann/Half": checks.BarNoPrint}
	if !maps.Equal(bars, want) {
		t.Errorf("bars %v", bars)
	}

	before := w.tree(t)
	done := w.remove(t, now.ID, albumcare.Pick{Pair: 0})
	if done.Done != 1 || done.Total != 1 || w.has("Ann/Sea/CD1") || w.has("Ann/Sea/CD2") {
		t.Fatalf("%+v", done)
	}
	w.back(t, done.Run)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// A removal that the end of the program cuts goes on: the album removed is not
// removed again, and the run keeps its number.
func TestTwiceOutlivesRestart(t *testing.T) {
	w := travel(t)
	for _, folder := range []string{"Ann/Fog", "Bo/Fog", "Cy/Fog"} {
		w.tracks(t, folder, ".flac", 1, 2)
	}
	w.heard(t)
	before := w.tree(t)

	journal := repos.NewJobs(w.db)
	runs := jobs.New()
	runs.Keep("runs", journal)
	w.library.UseRuns(repos.NewChanges(w.db), runs)
	cut, over := cuttable(t, runs)
	now := w.twice(t)
	w.cutAt(1, cut)
	if err := w.library.AskRemove(now.ID, []albumcare.Pick{{Pair: 0}, {Pair: 1}}); err != nil {
		t.Fatal(err)
	}
	number := w.library.Many().Run
	over()

	w.changes.Guard(nil)
	again := jobs.New()
	again.Keep("runs", journal)
	w.library.UseRuns(repos.NewChanges(w.db), again)
	restored(t, again)
	drain(t, again)
	done := w.library.Many()
	if done.Stage != albumcare.StageDone || done.Run != number || done.Done != 2 || len(done.Skipped) != 0 || w.has("Bo/Fog") || w.has("Cy/Fog") {
		t.Fatalf("%+v", done)
	}
	w.library.UseRuns(repos.NewChanges(w.db), served(t)) // drain ended the queue
	w.back(t, number)
	if got := w.tree(t); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}
