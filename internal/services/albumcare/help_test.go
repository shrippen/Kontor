package albumcare_test

// What these tests share with those of library, which no program code offers.

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// shelves names library.Service, so that suite can embed both services.
type shelves = library.Service

// suite is the library with its runs over many albums, as cmd/kontor wires
// them: what one of them offers is called on it.
type suite struct {
	*shelves
	*albumcare.Service
}

func suiteOf(albums *repos.Albums, marks *repos.Mark, folders files.Folders, rules *paths.Rules) suite {
	lib := library.New(albums, marks, folders, rules)
	return suite{lib, albumcare.New(lib, albums, folders, rules)}
}

func (s suite) UseChanges(changes *change.Service, queue *jobs.Queue) {
	s.shelves.UseChanges(changes, queue)
	s.Service.UseChanges(changes, queue)
}

func (s suite) UseJobs(queue *jobs.Queue, beat func() (int64, error)) {
	s.shelves.UseJobs(queue, beat)
	s.Service.UseJobs(queue, beat)
}

func (s suite) UseTags(used settings.Tags) {
	s.shelves.UseTags(used)
	s.Service.UseTags(used)
}

type world struct {
	folders files.Folders
	db      *sql.DB
	albums  *repos.Albums
	library suite
	changes *change.Service // set by editable
}

func newWorld(t *testing.T) world {
	t.Helper()
	return worldWith(t, "$albumartist/[$year] $album/$title")
}

// worldWith is a world whose library has one path rule.
func worldWith(t *testing.T, rule string) world {
	t.Helper()
	d := testkit.Database(t)
	folders, albums := testkit.Folders(t), repos.NewAlbums(d)
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: rule}}})
	if err != nil {
		t.Fatal(err)
	}
	return world{folders: folders, db: d, albums: albums, library: suiteOf(albums, repos.NewMark(d), folders, rules)}
}

func (w world) path(rel string) string { return filepath.Join(w.folders[model.RootLibrary], rel) }

func (w world) audio(t *testing.T, rel string, tags model.Tags) {
	t.Helper()
	testkit.Audio(t, w.path(rel), tags)
}

func (w world) scan(t *testing.T, want library.Result) {
	t.Helper()
	before := testkit.Tree(t, w.folders[model.RootLibrary])
	got, err := w.library.Scan(context.Background())
	if err != nil || got != want {
		t.Errorf("got %+v %v, want %+v", got, err, want)
	}
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootLibrary])) {
		t.Error("the scan changed the library")
	}
}

func (w world) count(t *testing.T, table string) (n int) {
	t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const (
	editFolder = "Ann/Fog"
	editWait   = 30 * time.Second
)

// editable is a world whose owner may edit, with nothing in it yet.
func editable(t *testing.T) world {
	t.Helper()
	w := newWorld(t)
	changes := change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(w.folders, apply.Writable), w.folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	w.library.UseChanges(changes, queue)
	w.changes = changes
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	return w
}

// misplaced are the albums the maintenance says belong elsewhere, and why.
func misplaced(t *testing.T, w world) []string {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hints {
		if h.Kind == model.HintFolder || h.Kind == model.HintRule || h.Kind == model.HintCase {
			out = append(out, fmt.Sprint(h.Kind, " ", h.Card.Folder))
		}
	}
	slices.Sort(out)
	return out
}

// held serves the queue with its worker kept busy, so what is asked only
// waits, and ends the program before it runs.
func held(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	began, done := make(chan struct{}), make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
}

// drain serves the queue until nothing waits.
func drain(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(editWait); len(queue.List()) > 0 || !queue.Serving(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}
