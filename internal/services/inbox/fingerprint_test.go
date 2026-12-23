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

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// ferry is the release "Night Ferry" by Test Duo of two tracks.
const ferry = "11111111-2222-3333-4444-555555555555"

// ears prints every file and knows every print from ferry; it counts.
type ears struct {
	sync.Mutex
	prints, lookups, running, most int
	err                            error
}

func (e *ears) Print(context.Context, string) (string, time.Duration, error) {
	e.Lock()
	e.prints++
	e.running++
	e.most = max(e.most, e.running)
	e.Unlock()

	time.Sleep(time.Millisecond)
	e.Lock()
	defer e.Unlock()
	e.running--
	return "AQAD", time.Second, nil
}

func (e *ears) Lookup(context.Context, string, time.Duration) (model.Heard, error) {
	e.Lock()
	defer e.Unlock()
	e.lookups++
	return model.Heard{Releases: []model.HeardRelease{{ID: ferry, Score: 0.9}}}, e.err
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
	w.UseFingerprint(e, e)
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
	if row.Problem != "" || len(row.Candidates) != 1 {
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

	if row := w.row(t, "preview/Bare"); row.Problem != errNoNames.Error() {
		t.Errorf("row %+v", row)
	}
	if row := w.row(t, "preview/Fog"); row.Problem != "" || row.Searched.IsZero() {
		t.Errorf("row %+v", row)
	}
	if e.most > printedAtOnce || e.lookups > 2*printedAtOnce+1 {
		t.Errorf("%d at once, %d lookups after a failure", e.most, e.lookups)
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
	if err := w.changes.Adopt(); err != nil {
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
