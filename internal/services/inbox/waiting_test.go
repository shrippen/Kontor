package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// waitWorld is a service whose MusicBrainz knows nothing and counts the
// searches; with down it is busy.
type waitWorld struct {
	tidy bool // the next planner tidies (E-18)
	// prefer is the wish of the next planner; group the editions MusicBrainz
	// lists of a release group, groupDown that it lists none but fails.
	prefer    settings.PreferRelease
	group     string
	groupDown bool
	*Service
	folders  files.Folders
	log      *repos.Changes
	matches  *repos.Matches
	db       *sql.DB
	onAsk    func(path string) // told of each request MusicBrainz answers
	searches int
	down     bool
	busy     atomic.Bool       // every request is answered with 503
	busyAt   atomic.Value      // the path answered with 503, a string
	onBusy   func()            // called before each 503
	answers  map[string]string // by path, else no releases
	refused  string            // the path answered with 414
	bad      string            // queries naming it are answered with 414
	asked    map[string]int    // how often each of those was asked
	onSearch func()            // called at each request
	deafen   func()            // no fingerprint is taken from here on
	mbClient *musicbrainz.Client
	wide     string // the release the wider search by any artist finds
}

func newWait(t *testing.T, folders ...string) *waitWorld {
	t.Helper()
	w := &waitWorld{folders: testkit.Folders(t), asked: map[string]int{}}
	mb := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		if path, _ := w.busyAt.Load().(string); w.busy.Load() || path == in.URL.Path {
			if w.onBusy != nil {
				w.onBusy()
			}
			http.Error(out, "busy", http.StatusServiceUnavailable)
			return
		}
		if w.onAsk != nil {
			w.onAsk(in.URL.Path)
		}
		// The wider search by any artist is part of the search before it.
		if strings.Contains(in.URL.Query().Get("query"), "AND tracks:") {
			_, _ = out.Write([]byte(`{"releases":[` + w.wide + `]}`))
			return
		}
		if w.group != "" && in.URL.Query().Get("release-group") != "" {
			if w.groupDown {
				http.Error(out, "gone", http.StatusForbidden)
				return
			}
			_, _ = out.Write([]byte(`{"releases":[` + w.group + `]}`))
			return
		}
		w.searches++
		if w.onSearch != nil {
			w.onSearch()
		}
		if w.down {
			http.Error(out, "gone", http.StatusForbidden)
			return
		}
		if query := in.URL.Query().Get("query"); w.bad != "" && strings.Contains(query, w.bad) {
			w.asked[query]++
			http.Error(out, "no", http.StatusRequestURITooLong)
			return
		}
		if in.URL.Path == w.refused {
			http.Error(out, "too long", http.StatusRequestURITooLong)
			return
		}
		if answer, ok := w.answers[in.URL.Path]; ok {
			_, _ = out.Write([]byte(answer))
			return
		}
		_, _ = out.Write([]byte(`{"releases":[]}`))
	}))
	t.Cleanup(mb.Close)
	w.mbClient = musicbrainz.New(mb.URL, "test")
	d := testkit.Database(t)
	for _, folder := range folders {
		testkit.Album(t, w.folders, folder, ".flac", 1)
	}
	log := repos.NewChanges(d)
	w.log, w.matches, w.db = log, repos.NewMatches(d), d
	rules := prepare.Rules{Paths: splitRules(t), Sure: 95, Quiet: 30 * time.Second, Again: []time.Duration{24 * time.Hour, 72 * time.Hour, 168 * time.Hour}}
	changes := change.New(log, repos.NewMark(d), apply.New(w.folders, apply.Writable), w.folders)
	planner := func() *prepare.Planner {
		rules.Tidy, rules.Prefer = w.tidy, w.prefer
		p := prepare.New(w.folders, testkit.Unpaced(musicbrainz.New(mb.URL, "test")), nil, changes, repos.NewAlbums(d), rules)
		p.Remember(repos.NewAnswers(d), 24*time.Hour*365, 24*time.Hour*365)
		return p
	}
	// A planner without fingerprints: the sound cannot be asked about.
	w.deafen = func() { w.prep = planner() }
	w.Service = New(planner(), w.folders, changes, w.matches, repos.NewAlbums(d), rules, jobs.New())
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
	if row := w.row(t, "preview/Bare"); row.Problem.Kind != model.ProblemNameless {
		t.Errorf("row %+v, want the problem %q", row, prepare.ErrNoNames)
	}
}

// What the files of such a folder tell is kept: its sound, and that they
// belong to several albums (E-10, E-12).
func TestSearchNoNamesKeeps(t *testing.T) {
	w := newWait(t)
	for name, tags := range map[string]model.Tags{
		"01": {"TITLE": {"One"}},
		"02": {"TITLE": {"Two"}, "ALBUM": {"Fog"}, "ARTIST": {"Ann"}},
		"03": {"TITLE": {"Three"}, "ALBUM": {"Fog"}, "ARTIST": {"Ann"}},
		"04": {"TITLE": {"Four"}, "ALBUM": {"Sea"}, "ARTIST": {"Bo"}},
		"05": {"TITLE": {"Five"}, "ALBUM": {"Sea"}, "ARTIST": {"Bo"}},
	} {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/Bare", name+".flac"), tags)
	}
	w.pass(t, time.Now().Add(time.Minute))
	row := w.row(t, "preview/Bare")
	if !row.Problem.Any() || len(row.Albums) < 2 || row.Sound.Tracks != 5 {
		t.Errorf("problem %q, %d albums, %d tracks of sound", row.Problem, len(row.Albums), row.Sound.Tracks)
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
	broken.Problem = model.FolderProblem{Kind: model.ProblemImport, Text: "no space"}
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
	if got := w.row(t, "prepare/Broken"); !got.Problem.Any() {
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

// planned stores a preview of the folder made at the time.
func (w *waitWorld) planned(t *testing.T, folder string, at time.Time) {
	t.Helper()
	from := model.Place{Root: model.RootInbox, Rel: folder + "/track 1.flac"}
	_, err := w.log.Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StatePlanned, Folder: "A/B", Created: at, Steps: []model.Step{
		{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: "A/B/1.flac"}},
		{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "x/1.flac"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
}

// A preview holds the search back only while it can be stored: once stale,
// the folder is searched again, and the page says when.
func TestWaitingStalePreview(t *testing.T) {
	w := newWait(t, "prepare/Current", "prepare/Stale")
	served(t, w.Service)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	w.planned(t, "prepare/Current", now.Add(time.Hour))
	w.planned(t, "prepare/Stale", now.Add(-time.Hour))
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	w.recheck() // as a pass or the job that planned would

	results, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.PlanID == 0 {
			t.Fatalf("%s shows no preview", r.Folder)
		}
		if stale := r.Folder == "prepare/Stale"; r.Stale != stale || r.Next.IsZero() == stale {
			t.Errorf("%s: stale %v, next %v", r.Folder, r.Stale, r.Next)
		}
	}
	if got, err := w.Waiting(); err != nil || got.All != 2 || got.Ready != 1 {
		t.Errorf("%+v wait, %v; only the current preview is ready", got, err)
	}
	if n := w.pass(t, now.Add(25*time.Hour)); n != 1 {
		t.Errorf("%d searches, want 1 (prepare/Stale)", n)
	}
}

// The page tells of a hit only while the owner's preview is what comes next.
func TestHit(t *testing.T) {
	hit := Result{Found: model.Found{Folder: "prepare/Fog"}, Sure: true, Askable: true}
	if !hit.Hit() {
		t.Error("a sure release is no hit")
	}
	for name, change := range map[string]func(*Result){
		"in preview": func(r *Result) { r.Folder = "preview/Fog" },
		"not sure":   func(r *Result) { r.Sure = false },
		"read only":  func(r *Result) { r.Askable = false },
		"stored":     func(r *Result) { r.Import = model.StateApplied },
		"a problem": func(r *Result) {
			r.Problem = model.FolderProblem{Kind: model.ProblemPreview, Text: "number of tracks differs"}
		},
		"a preview":       func(r *Result) { r.PlanID = 1 },
		"a preview comes": func(r *Result) { r.Computing = true },
	} {
		r := hit
		if change(&r); r.Hit() {
			t.Errorf("%s: a hit", name)
		}
	}
	hit.PlanID, hit.Stale = 1, true
	if !hit.Hit() {
		t.Error("a stale preview hides the hit")
	}
}

// A problem noted while the search ran stays: the owner has not seen it.
func TestSearchKeepsNewProblem(t *testing.T) {
	w := newWait(t, "prepare/Fog")
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	before := w.row(t, "prepare/Fog")
	failed := before
	failed.Problem = model.FolderProblem{Kind: model.ProblemPreview, Text: "no space"}
	if err := w.matches.Set(failed); err != nil {
		t.Fatal(err)
	}
	if _, err := w.searchAgain(context.Background(), before, now.Add(time.Hour), 2, prepare.AskAnew); err != nil {
		t.Fatal(err)
	}
	if got := w.row(t, "prepare/Fog").Problem; got != failed.Problem {
		t.Errorf("problem %q, want %q", got, failed.Problem)
	}
}

// A search that finds a sure release for a folder of prepare reports it, the
// first one too; one of preview or one not sure does not (W-03).
func TestReportHit(t *testing.T) {
	w := newWait(t)
	var told []model.Hit
	w.OnHit(func(hit model.Hit) error {
		told = append(told, hit)
		return nil
	})
	sure := []model.Candidate{{ReleaseID: "rel-1", Artist: "Ann", Title: "Fog", Match: 99}}

	tell := func(f model.Found) {
		if err := w.report(f); err != nil {
			t.Error(err)
		}
	}
	tell(model.Found{Folder: "preview/Fog", Candidates: sure})
	tell(model.Found{Folder: "prepare/Fog", Candidates: []model.Candidate{{ReleaseID: "rel-1", Match: 50}}})
	tell(model.Found{Folder: "prepare/Fog", Candidates: sure, Problem: model.FolderProblem{Kind: model.ProblemOther, Text: "broken"}})
	tell(model.Found{Folder: "prepare/Fog", Candidates: sure})

	want := []model.Hit{{Folder: "prepare/Fog", ReleaseID: "rel-1", Artist: "Ann", Title: "Fog"}}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("told %+v", told)
	}
}

// A hit is reported before its search is stored: else a crash in between, or
// a report that fails, would lose it, as a sure folder is not searched again.
func TestReportFirst(t *testing.T) {
	w := newWait(t, "prepare/Fog")
	broken := errors.New("broken")
	w.OnHit(func(model.Hit) error { return broken })

	found := model.Found{Folder: "prepare/Fog", Candidates: []model.Candidate{{ReleaseID: "rel-1", Match: 99}}}
	if err := w.keepFound(context.Background(), found); !errors.Is(err, broken) {
		t.Errorf("%v", err)
	}
	all, err := w.matches.All()
	if err != nil || len(all) != 0 {
		t.Errorf("stored %+v, %v", all, err)
	}
}
