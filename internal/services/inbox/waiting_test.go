package inbox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// waitWorld is a service whose MusicBrainz knows nothing and counts the
// searches; with down it is busy.
type waitWorld struct {
	*Service
	folders  files.Folders
	matches  *repos.Matches
	searches int
	down     bool
}

func newWait(t *testing.T, folders ...string) *waitWorld {
	t.Helper()
	w := &waitWorld{folders: testkit.Folders(t)}
	mb := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, _ *http.Request) {
		w.searches++
		if w.down {
			http.Error(out, "gone", http.StatusForbidden)
			return
		}
		_, _ = out.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	for _, folder := range folders {
		testkit.Album(t, w.folders, folder, ".flac", 1)
	}
	log := repos.NewChanges(d)
	w.matches = repos.NewMatches(d)
	rules := Rules{Paths: splitRules(t), Sure: 95, Quiet: 30 * time.Second, Again: []time.Duration{24 * time.Hour, 72 * time.Hour, 168 * time.Hour}}
	w.Service = New(w.folders, musicbrainz.New(mb.URL, "test"), nil, change.New(log, repos.NewMark(d), apply.New(w.folders, apply.Writable), w.folders), w.matches, repos.NewAlbums(d), rules, jobs.New())
	w.Remember(repos.NewAnswers(d), 24*time.Hour*365, 24*time.Hour*365)
	return w
}

func (w *waitWorld) pass(t *testing.T, now time.Time) int {
	t.Helper()
	before := w.searches
	if err := w.Pass(context.Background(), now, AlsoImport); err != nil {
		t.Fatal(err)
	}
	return w.searches - before
}

func (w *waitWorld) row(t *testing.T, folder string) model.Found {
	t.Helper()
	all, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	return all[folder]
}

// A folder whose tags name no album is listed with that as its problem, so
// the owner can give it an ID; it is not read again on each pass.
func TestSearchNoNames(t *testing.T) {
	w := newWait(t)
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/Bare/01.flac"), model.Tags{"TITLE": {"One"}})
	w.pass(t, time.Now().Add(time.Minute))
	if row := w.row(t, "preview/Bare"); row.Problem != errNoNames.Error() {
		t.Errorf("row %+v, want the problem %q", row, errNoNames)
	}
}

// prepare is searched again after 1, 3 and 7 days, then every 7, always at
// MusicBrainz, not from a kept answer; preview only once (W-01).
func TestWaitingSearchedAgain(t *testing.T) {
	w := newWait(t, "prepare/Fog", "preview/Fog")
	const day = 24 * time.Hour
	now := time.Now().Add(time.Minute)
	if n := w.pass(t, now); n == 0 {
		t.Fatal("no first search")
	}
	for i, wait := range []time.Duration{day, 3 * day, 7 * day, 7 * day} {
		if n := w.pass(t, now.Add(wait-time.Minute)); n != 0 {
			t.Errorf("search %d: %d requests too early", i+2, n)
		}
		if next := w.next(w.row(t, "prepare/Fog")); !next.Equal(now.Add(wait)) {
			t.Errorf("search %d: next %v, want %v", i+2, next, now.Add(wait))
		}
		now = now.Add(wait)
		if n := w.pass(t, now); n != 1 {
			t.Errorf("search %d: %d requests, want 1", i+2, n)
		}
	}

	// Written to again, it starts anew.
	file := filepath.Join(w.folders[model.RootInbox], "prepare/Fog/track 1.flac")
	if err := os.Chtimes(file, now, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	w.pass(t, now)
	if next := w.next(w.row(t, "prepare/Fog")); !next.Equal(now.Add(day)) {
		t.Errorf("after a write: next %v, want %v", next, now.Add(day))
	}
}

// What was found waits for the owner: a sure release, a preview of the
// owner's and a problem are not searched away. A failed search counts for
// none.
func TestWaitingHolds(t *testing.T) {
	w := newWait(t, "prepare/Sure", "prepare/Broken", "prepare/Open")
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	sure, broken := w.row(t, "prepare/Sure"), w.row(t, "prepare/Broken")
	sure.Candidates = []model.Candidate{{ReleaseID: "r", Match: 99}}
	broken.Problem = "import: no space"
	for _, row := range []model.Found{sure, broken} {
		if err := w.matches.Set(row); err != nil {
			t.Fatal(err)
		}
	}

	w.down = true
	now = now.Add(25 * time.Hour)
	w.pass(t, now)
	if got := w.row(t, "prepare/Open").Tries; got != 1 {
		t.Errorf("%d tries after a failed search, want 1", got)
	}
	w.down = false
	if n := w.pass(t, now); n != 1 {
		t.Errorf("%d searches, want 1 (prepare/Open)", n)
	}
	if got := w.row(t, "prepare/Sure"); len(got.Candidates) != 1 {
		t.Error("the sure release is gone")
	}
	if got := w.row(t, "prepare/Broken"); got.Problem == "" {
		t.Error("the problem is gone")
	}
}

// A full waiting place is searched a few at a time, so auto does not wait
// for it.
func TestWaitingBatch(t *testing.T) {
	var folders []string
	for i := range waitBatch + 3 {
		folders = append(folders, fmt.Sprintf("prepare/Album %02d", i))
	}
	w := newWait(t, folders...)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	if all, _ := w.matches.All(); len(all) != waitBatch {
		t.Errorf("%d searched in one pass, want %d", len(all), waitBatch)
	}
	w.pass(t, now)
	if all, _ := w.matches.All(); len(all) != len(folders) {
		t.Errorf("%d searched after two passes, want %d", len(all), len(folders))
	}
}

// The owner's "search now" searches at once and leaves the beat; it takes
// no folder from bootleg and none that is not listed.
func TestSearchNow(t *testing.T) {
	w := newWait(t, "prepare/Fog", "bootleg/Live")
	w.pass(t, time.Now().Add(time.Minute))
	if _, _, err := w.AskSearches([]string{"prepare/Fog"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("no queue is served: %v", err)
	}
	served(t, w.Service)
	taken, skipped, err := w.AskSearches([]string{"prepare/Fog", "bootleg/Live", "prepare/None"})
	if err != nil || taken != 1 || skipped != 2 {
		t.Fatalf("%d taken, %d skipped, %v", taken, skipped, err)
	}

	before, row := w.searches, w.row(t, "prepare/Fog")
	if err := w.takeAsked(context.Background(), ask{kind: askSearch, folder: "prepare/Fog"}); err != nil {
		t.Fatal(err)
	}
	now := w.row(t, "prepare/Fog")
	if w.searches != before+1 || now.Tries != row.Tries || now.Searched.Equal(row.Searched) {
		t.Errorf("%d searches, row %+v", w.searches-before, now)
	}
}
