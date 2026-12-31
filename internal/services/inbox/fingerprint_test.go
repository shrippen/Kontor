package inbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// As prepare has them: the most files a folder may hold to be asked about,
// and how many are decoded at a time.
const (
	mostPrinted   = 40
	printedAtOnce = 2
)

// ferry is the release "Night Ferry" by Test Duo of two tracks.
const ferry = "11111111-2222-3333-4444-555555555555"

// ears prints every file and knows every print from ferry; it counts.
type ears struct {
	sync.Mutex
	prints, lookups, running, most int
	err                            error
	unknown                        bool // no release is known
	// recordings says what a file sounds like, by its name; nil: nothing.
	recordings map[string]string
}

func (e *ears) Print(_ context.Context, file string) (string, time.Duration, error) {
	e.Lock()
	e.prints++
	e.running++
	e.most = max(e.most, e.running)
	e.Unlock()

	time.Sleep(time.Millisecond)
	e.Lock()
	defer e.Unlock()
	e.running--
	return "AQAD" + filepath.Base(file), time.Second, nil
}

func (e *ears) Lookup(_ context.Context, print string, _ time.Duration) (model.Heard, error) {
	e.Lock()
	defer e.Unlock()
	e.lookups++
	if e.unknown {
		return model.Heard{}, e.err
	}
	out := model.Heard{Releases: []model.HeardRelease{{ID: ferry, Score: 0.9}}}
	if id := e.recordings[strings.TrimPrefix(print, "AQAD")]; id != "" {
		out.Recordings = []string{id}
	}
	return out, e.err
}

// newEars is a world whose MusicBrainz finds nothing by name but holds ferry.
func newEars(t *testing.T) (*waitWorld, *ears) {
	t.Helper()
	w := newWait(t)
	data, err := os.ReadFile("../../wrkit/testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	w.answers = map[string]string{"/release/" + ferry: string(data)}
	e := &ears{}
	w.prep.UseFingerprint(e, e)
	return w, e
}

// files writes n files into an inbox folder, each with the tags of(i).
func (w *waitWorld) files(t *testing.T, folder string, n int, of func(i int) model.Tags) {
	t.Helper()
	for i := 1; i <= n; i++ {
		tags := model.Tags{}
		if of != nil {
			tags = of(i)
		}
		// A comment of its own: each file has a hash of its own.
		tags["COMMENT"] = []string{fmt.Sprint(folder, i)}
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, fmt.Sprintf("%02d.flac", i)), tags)
	}
}

// A folder without tags gets the release its sound tells, and keeps it: a
// second search asks nothing.
func TestFingerprintUntagged(t *testing.T) {
	w, e := newEars(t)
	w.files(t, "preview/Bare", 2, nil)
	w.pass(t, time.Now().Add(time.Minute))

	row := w.row(t, "preview/Bare")
	if row.Problem.Any() || len(row.Candidates) != 1 {
		t.Fatalf("row %+v", row)
	}
	got := row.Candidates[0]
	if got.ReleaseID != ferry || got.Title != "Night Ferry" || got.Year != 2018 || got.Tracks != 2 || !got.ByFingerprint || !got.Untold {
		t.Errorf("candidate %+v", got)
	}

	found, err := w.Search(context.Background(), "preview/Bare")
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	if e.prints != 2 || e.lookups != 2 {
		t.Errorf("%d prints, %d lookups, want 2 each", e.prints, e.lookups)
	}
}

// No question for a sure release by name, a bootleg or a large folder.
func TestFingerprintUnasked(t *testing.T) {
	w, e := newEars(t)
	w.answers["/release"] = `{"releases":[{"id":"` + ferry + `","title":"Night Ferry","track-count":2}]}`
	w.files(t, "preview/Ferry", 2, func(i int) model.Tags {
		return model.Tags{"ALBUM": {"Night Ferry"}, "ALBUMARTIST": {"Test Duo"}}
	})
	w.files(t, "bootleg/Bare", 1, nil)
	w.files(t, "preview/Large", mostPrinted+1, nil)
	w.pass(t, time.Now().Add(time.Minute))

	row := w.row(t, "preview/Ferry")
	if !isSure(row, w.rules.Sure) || row.Candidates[0].ByFingerprint {
		t.Fatalf("not sure by name: %+v", row.Candidates)
	}
	if _, err := w.Search(context.Background(), "bootleg/Bare"); err == nil {
		t.Error("a bootleg without names was searched")
	}
	if e.prints != 0 || e.lookups != 0 {
		t.Errorf("%d prints, %d lookups", e.prints, e.lookups)
	}
}

// A service that fails leaves the search as it was, and stops asking.
func TestFingerprintFails(t *testing.T) {
	w, e := newEars(t)
	e.err = errors.New("down")
	w.files(t, "preview/Bare", 8, nil)
	w.files(t, "preview/Fog", 1, func(int) model.Tags { return model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}} })
	w.pass(t, time.Now().Add(time.Minute))

	if row := w.row(t, "preview/Bare"); row.Problem.Kind != model.ProblemNameless {
		t.Errorf("row %+v", row)
	}
	if row := w.row(t, "preview/Fog"); row.Problem.Any() || row.Searched.IsZero() {
		t.Errorf("row %+v", row)
	}
	if e.most > printedAtOnce || e.lookups > 2*printedAtOnce+1 {
		t.Errorf("%d at once, %d lookups after a failure", e.most, e.lookups)
	}
}

// A folder whose sound got no answer is asked about again an hour later, with
// or without names in its tags, in prepare too; what MusicBrainz said is kept.
func TestFingerprintOutage(t *testing.T) {
	w, e := newEars(t)
	e.err = errors.New("status 503")
	w.files(t, "preview/Bare", 2, nil)
	w.files(t, "prepare/Bare", 2, nil)
	w.files(t, "preview/Fog", 2, func(int) model.Tags { return model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}} })
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	e.err = nil
	asked := e.lookups
	w.pass(t, now.Add(prepare.UnheardAgain-time.Minute))
	if e.lookups != asked {
		t.Errorf("%d lookups too early", e.lookups-asked)
	}
	w.pass(t, now.Add(prepare.UnheardAgain))
	for _, folder := range []string{"preview/Bare", "prepare/Bare", "preview/Fog"} {
		row := w.row(t, folder)
		if len(row.Candidates) != 1 || row.Problem.Any() || row.Unheard || row.Tries != 1 {
			t.Errorf("%s: %+v", folder, row)
		}
	}
	if n := w.pass(t, now.Add(2*prepare.UnheardAgain)); n != 0 {
		t.Errorf("%d requests once all are known", n)
	}
}

// A key that is refused is tried once; with a good one, after a restart, the
// folders are asked about, as those searched before there was a key.
func TestFingerprintRefused(t *testing.T) {
	w, e := newEars(t)
	e.err = fmt.Errorf("acoustid: %w", model.ErrKeyRefused)
	w.files(t, "preview/Bare", 1, nil)
	w.files(t, "preview/Other", 1, nil)
	now := time.Now().Add(time.Minute)
	for i := range 3 {
		w.pass(t, now.Add(time.Duration(i)*prepare.UnheardAgain))
	}
	if e.lookups != 1 {
		t.Errorf("%d lookups with a refused key", e.lookups)
	}

	e.err = nil
	w.prep.UseFingerprint(e, e)
	w.pass(t, now.Add(3*prepare.UnheardAgain))
	for _, folder := range []string{"preview/Bare", "preview/Other"} {
		if row := w.row(t, folder); len(row.Candidates) != 1 {
			t.Errorf("%s: %+v", folder, row)
		}
	}
}

// What the sound told stays when it cannot be asked about any more.
func TestFingerprintKept(t *testing.T) {
	w, e := newEars(t)
	w.files(t, "prepare/Bare", 1, nil)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.deafen()
	w.pass(t, now.Add(25*time.Hour))
	if row := w.row(t, "prepare/Bare"); len(row.Candidates) != 1 || row.Problem.Any() || row.Tries != 2 || e.lookups != 1 {
		t.Errorf("%d lookups, row %+v", e.lookups, row)
	}
}

// What the sound told goes with a folder to another lane while the key is
// refused. A file added there is unheard: the hit goes.
func TestFingerprintMoved(t *testing.T) {
	w, e := newEars(t)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.files(t, "prepare/Bare", 1, nil)
	w.files(t, "prepare/More", 1, nil)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.deafen()
	for _, folder := range []string{"prepare/Bare", "prepare/More"} {
		move := ask{kind: askMove, folder: folder, wish: wish{Lane: previewLane}}
		if err := w.shelveLocked(context.Background(), w.row(t, folder), move); err != nil {
			t.Fatal(err)
		}
	}
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/More/02.flac"), model.Tags{})
	w.pass(t, now.Add(time.Hour))

	row := w.row(t, "preview/Bare")
	if len(row.Candidates) != 1 || !row.Candidates[0].ByFingerprint || row.Problem.Any() || !row.Unheard || row.Changed.Unix() == 0 {
		t.Errorf("moved: %+v", row)
	}
	if row := w.row(t, "preview/More"); len(row.Candidates) != 0 {
		t.Errorf("a file added: %+v", row)
	}
	if e.lookups != 2 {
		t.Errorf("%d lookups with a refused key", e.lookups)
	}
}

// heardSure is a world whose folder of prepare the sound told surely, with a
// key that is refused from then on.
func heardSure(t *testing.T) (*waitWorld, time.Time) {
	t.Helper()
	w, _ := newEars(t)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.files(t, "prepare/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	if row := w.row(t, "prepare/Fer"); !isSure(row, w.rules.Sure) || !row.Candidates[0].ByFingerprint {
		t.Fatalf("not sure by sound: %+v", row)
	}

	w.deafen()
	return w, now
}

// movedSure is heardSure with the folder moved to auto.
func movedSure(t *testing.T) (*waitWorld, time.Time) {
	t.Helper()
	w, now := heardSure(t)
	move := ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}
	if err := w.takeAsked(context.Background(), move); err != nil {
		t.Fatal(err)
	}
	return w, now.Add(time.Hour)
}

func ferryTags(album, artist string) func(int) model.Tags {
	return func(i int) model.Tags {
		return model.Tags{"ALBUM": {album}, "ALBUMARTIST": {artist}, "TRACKNUMBER": {fmt.Sprint(i)}}
	}
}

// imported says whether the files of an inbox folder left it.
func (w *waitWorld) imported(folder string) bool {
	_, err := os.Stat(filepath.Join(w.folders[model.RootInbox], folder, "01.flac"))
	return errors.Is(err, fs.ErrNotExist)
}

// retag names another album in the files of heardSure: names as long as the
// old ones and the same comments keep their size.
func retag(t *testing.T, dir string) {
	t.Helper()
	of := ferryTags("Other Album", "Some Duo")
	for i := 1; i <= 2; i++ {
		tags := of(i)
		tags["COMMENT"] = []string{fmt.Sprint("prepare/Fer", i)}
		testkit.Audio(t, filepath.Join(dir, fmt.Sprintf("%02d.flac", i)), tags)
	}
}

// A folder written after the ask was checked is not moved: the row would
// take the old hit for what is there now.
func TestFingerprintRetaggedMoving(t *testing.T) {
	w, now := heardSure(t)
	row := w.row(t, "prepare/Fer")
	retag(t, filepath.Join(w.folders[model.RootInbox], "prepare/Fer"))
	move := ask{kind: askMove, folder: "prepare/Fer", wish: wish{Lane: autoLane}}
	if err := w.shelveLocked(context.Background(), row, move); err != nil {
		t.Fatal(err)
	}
	if w.imported("prepare/Fer") {
		t.Error("moved")
	}

	w.pass(t, now.Add(time.Hour))
	if row := w.row(t, "prepare/Fer"); w.imported("prepare/Fer") || row.Folder == "" {
		t.Errorf("row %+v", row)
	}
}

// Files retagged after a move keep their size, in FLAC: the old hit is not
// theirs, also when the editor puts the time of writing back.
func TestFingerprintRetagged(t *testing.T) {
	for name, restore := range map[string]bool{"time of writing": false, "time put back": true} {
		t.Run(name, func(t *testing.T) {
			w, later := movedSure(t)
			dir := filepath.Join(w.folders[model.RootInbox], "auto/Fer")
			before := map[string]os.FileInfo{}
			for _, file := range []string{"01.flac", "02.flac"} {
				info, err := os.Stat(filepath.Join(dir, file))
				if err != nil {
					t.Fatal(err)
				}
				before[file] = info
			}
			retag(t, dir)
			for file, was := range before {
				path := filepath.Join(dir, file)
				if info, err := os.Stat(path); err != nil || info.Size() != was.Size() {
					t.Fatalf("size changed: the case tests nothing (%v)", err)
				}
				if !restore {
					continue
				}
				if err := os.Chtimes(path, was.ModTime(), was.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			w.pass(t, later)

			if w.imported("auto/Fer") {
				t.Error("imported")
			}
			if row := w.row(t, "auto/Fer"); len(row.Candidates) != 0 {
				t.Errorf("old hit: %+v", row)
			}
		})
	}
}

// A moved folder is not imported before it was searched where it lies.
func TestFingerprintMovedUnsearched(t *testing.T) {
	w, later := movedSure(t)
	current, err := w.holding(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.importSure(context.Background(), later, current); err != nil {
		t.Fatal(err)
	}
	if w.imported("auto/Fer") {
		t.Fatal("imported without a search")
	}

	w.pass(t, later)
	if !w.imported("auto/Fer") {
		t.Errorf("not imported after the search: %+v", w.row(t, "auto/Fer"))
	}
}

// What the owner asks for right after a move is done.
func TestFingerprintMovedAsk(t *testing.T) {
	w, _ := movedSure(t)
	back := ask{kind: askMove, folder: "auto/Fer", wish: wish{Lane: previewLane}}
	if err := w.takeAsked(context.Background(), back); err != nil {
		t.Fatal(err)
	}
	if row := w.row(t, "preview/Fer"); len(row.Candidates) != 1 {
		t.Errorf("ask dropped: %+v", w.row(t, "auto/Fer"))
	}
}

// A folder of prepare without names is asked about on the beat: AcoustID may
// learn of it.
func TestFingerprintLearnt(t *testing.T) {
	w, e := newEars(t)
	w.prep.Remember(repos.NewAnswers(w.db), 24*time.Hour*365, time.Nanosecond)
	e.unknown = true
	w.files(t, "prepare/Bare", 1, nil)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	if row := w.row(t, "prepare/Bare"); !row.Problem.Any() || row.Unheard {
		t.Fatalf("row %+v", row)
	}

	e.unknown = false
	w.pass(t, now.Add(24*time.Hour))
	if row := w.row(t, "prepare/Bare"); len(row.Candidates) != 1 || row.Problem.Any() || row.Tries != 2 {
		t.Errorf("row %+v", row)
	}
}

// A release by name that fits but has more tracks is not sure: the sound may
// know the smaller one.
func TestFingerprintMissing(t *testing.T) {
	w, e := newEars(t)
	w.answers["/release"] = `{"releases":[{"id":"` + ferry + `","title":"Night Ferry","track-count":2}]}`
	w.files(t, "preview/Ferry", 1, func(int) model.Tags {
		return model.Tags{"ALBUM": {"Night Ferry"}, "ALBUMARTIST": {"Test Duo"}}
	})
	w.pass(t, time.Now().Add(time.Minute))
	if row := w.row(t, "preview/Ferry"); len(row.Candidates) != 1 || row.Candidates[0].Missing != 1 || e.lookups != 1 {
		t.Errorf("%d lookups, row %+v", e.lookups, row)
	}
}

// A search of prepare that comes again asks nothing anew, and at most two
// files are decoded at a time.
func TestFingerprintPrepare(t *testing.T) {
	w, e := newEars(t)
	w.files(t, "prepare/Bare", 6, nil)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	w.pass(t, now.Add(25*time.Hour))

	if row := w.row(t, "prepare/Bare"); row.Tries != 2 || len(row.Candidates) != 1 {
		t.Errorf("row %+v", row)
	}
	if e.prints != 6 || e.lookups != 6 || e.most > printedAtOnce {
		t.Errorf("%d prints, %d lookups, %d at once", e.prints, e.lookups, e.most)
	}
}

// In auto nothing imports itself for its sound alone: neither without tags
// nor with an album name alone, which scores 100 (E-05).
func TestFingerprintAuto(t *testing.T) {
	w, _ := newEars(t)
	if err := (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	w.files(t, "auto/Bare", 2, nil)
	// The numbers would let an import tell which file is which track.
	w.files(t, "auto/Named", 2, func(i int) model.Tags {
		return model.Tags{"ALBUM": {"Night Ferry"}, "TRACKNUMBER": {fmt.Sprint(i)}}
	})
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	w.pass(t, now.Add(time.Minute))

	for _, folder := range []string{"auto/Bare", "auto/Named"} {
		row := w.row(t, folder)
		if len(row.Candidates) != 1 || isSure(row, w.rules.Sure) {
			t.Errorf("%s: %+v", folder, row)
		}
		if id, _, err := w.changes.Tried(folder); err != nil || id != 0 {
			t.Errorf("%s: change %d %v", folder, id, err)
		}
	}
	if got := w.row(t, "auto/Named").Candidates[0].Match; got != 100 {
		t.Errorf("match %v: the case tests nothing", got)
	}
}

// Untagged files of the same length cannot be told apart; what their sound is
// known as places them (E-16), with the answers of the search. Without
// fingerprints they stay unplaced.
func TestPreviewBySound(t *testing.T) {
	w, e := newEars(t)
	const harbour, sea = "dddddddd-0001-3333-4444-555555555555", "dddddddd-0002-3333-4444-555555555555"
	e.recordings = map[string]string{"01.flac": sea, "02.flac": harbour}
	w.files(t, "preview/Bare", 2, nil)
	w.pass(t, time.Now().Add(time.Minute))

	p, err := w.Preview(context.Background(), "preview/Bare", ferry, model.OriginOwner)
	must(t, err)
	got := map[string]string{}
	for _, step := range p.Change.Steps {
		if step.Kind == model.StepCopy {
			got[filepath.Base(step.From.Rel)] = strings.TrimSuffix(filepath.Base(step.To.Rel), ".flac")
		}
	}
	if got["01.flac"] != "Open Sea" || got["02.flac"] != "Harbour" {
		t.Errorf("copies %v", got)
	}
	if e.prints != 2 || e.lookups != 2 {
		t.Errorf("%d prints, %d lookups: asked twice for the same", e.prints, e.lookups)
	}

	w.deafen()
	if _, err := w.Preview(context.Background(), "preview/Bare", ferry, model.OriginOwner); err == nil {
		t.Error("placed without any hint")
	}
}
