package bookcare

// What these tests share with those of books, which no program code offers.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/originals"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// told gives every file the same chapters and counts how often it is asked.
type told struct {
	chapters []model.Chapter
	err      error

	mu    sync.Mutex
	asked []string
}

func libraryOn(d *sql.DB, name string, folders files.Folders) books.Library {
	return books.Library{Name: name, Folders: folders, Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name)}
}

func (c *told) Chapters(_ context.Context, file string) ([]model.Chapter, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, filepath.Base(file))
	return c.chapters, c.err
}

// fresh returns a service with one empty library and its folder.
func fresh(t *testing.T) (*books.Service, string) {
	t.Helper()
	folders := testkit.Folders(t)
	return books.New([]books.Library{libraryOn(testkit.Database(t), novels, folders)}), folders[model.RootLibrary]
}

func atOnce(look func() error) error { return look() }

func scanned(t *testing.T, s *books.Service, want books.Result) {
	t.Helper()
	got, err := s.Scan(context.Background(), novels, atOnce)
	if err != nil || got != want {
		t.Fatalf("scan: %+v, %v, want %+v", got, err, want)
	}
}

func book(t *testing.T, s *books.Service, folder string) model.BookEntry {
	t.Helper()
	found, err := s.Book(novels, folder)
	if err != nil {
		t.Fatalf("%s: %v", folder, err)
	}
	return found
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var fogBook = model.Book{Title: "Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob Ray"}, Date: "2020", ASIN: "B000000001", Description: "It is dark."}

// joiner makes an m4b of nothing but notes what it is asked for.
type joiner struct {
	t        *testing.T
	calls    [][]string // the parts, by their names as chapters
	chapters []model.Chapter
	do       func(ctx context.Context, to string) error // instead, or nil
}

const (
	novels      = "novels"
	checkedBook = "Ann Lee/Fog/Fog.m4b"
	seaBook     = "Ann Lee/Sea/Sea.m4b"
	partOne     = "Fog/1.mp3"
)

// intake is two libraries with one inbox, trash and work folders of their own.
type intake struct {
	*books.Service
	orig *originals.Service
	*Care
	in      books.Inbox // what was handed in: its queues are these
	db      *sql.DB
	folders map[string]files.Folders
	joiner  *joiner
	changes change.Libraries
}

func newIntake(t *testing.T) intake {
	t.Helper()
	first, second := testkit.Folders(t), testkit.Folders(t)
	second[model.RootInbox] = first[model.RootInbox]
	work := filepath.Join(t.TempDir(), "work")
	first[model.RootWork], second[model.RootWork] = work, work
	w := intake{db: testkit.Database(t), folders: map[string]files.Folders{novels: first, plays: second}, joiner: &joiner{t: t}, changes: change.Libraries{}}
	// The service of the music is there as in the program: adopting looks at it.
	music := testkit.Folders(t)
	w.changes[model.MusicLibrary] = change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(music, apply.Writable), music)
	for name, folders := range w.folders {
		w.use(name, apply.New(folders, apply.Writable))
		if err := w.changes.Adopt(name); err != nil {
			t.Fatal(err)
		}
	}
	w.restart(t)
	return w
}

func (w intake) use(name string, writer change.Writer) {
	w.changes[name] = change.New(repos.NewChanges(w.db).Of(name), repos.NewMark(w.db).Of(name), writer, w.folders[name])
}

// restart is the program started anew: only the files and the database are left.
func (w *intake) restart(t *testing.T) {
	t.Helper()
	var libraries []books.Library
	for name, inbox := range map[string]string{novels: "auto/Audiobooks", plays: "auto/AudioDrama"} {
		rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/%if{$year,$year - }$title%if{$narrator, {$narrator$}}/$title"}}})
		if err != nil {
			t.Fatal(err)
		}
		one := libraryOn(w.db, name, w.folders[name])
		one.Inbox, one.Paths, one.Changes = inbox, rules, w.changes[name]
		libraries = append(libraries, one)
	}
	w.Service = books.New(libraries)
	w.orig = originals.New(w.Service)
	w.Care = New(w.Service, w.orig)
	// Only the queue of the inbox is served; the others wait to be.
	w.handIn(books.Inbox{Waiting: repos.NewWaitingBooks(w.db), Queue: jobs.New(), Fixes: jobs.New(), Looks: jobs.New(), Joiner: w.joiner})
	w.orig.Resume()
	serving(t, w.in.Queue)
}

// handIn hands the service its inbox.
func (w *intake) handIn(in books.Inbox) {
	w.in = in
	w.UseInbox(in)
}

// keeping is the program as it starts, its queues keeping their jobs in the
// database and not served yet.
func (w *intake) keeping(t *testing.T) (joins, fixes *jobs.Queue) {
	t.Helper()
	w.restart(t)
	journal := repos.NewJobs(w.db)
	joins, fixes = jobs.New(), jobs.New()
	joins.Keep("joins", journal)
	fixes.Keep("fixes", journal)
	w.handIn(books.Inbox{Waiting: repos.NewWaitingBooks(w.db), Queue: joins, Fixes: fixes, Looks: jobs.New(), Joiner: w.joiner})
	w.orig = originals.New(w.Service)
	w.orig.Resume()
	w.Care = New(w.Service, w.orig)
	return joins, fixes
}

func (w intake) annPath(rel string) string {
	return filepath.Join(w.folders[novels][model.RootLibrary], "Ann", rel)
}

func (w intake) rescan(t *testing.T) {
	t.Helper()
	if _, err := w.Scan(t.Context(), novels, atOnce); err != nil {
		t.Fatal(err)
	}
}

func upTo(n uint64) (out []uint64) {
	for seed := range n {
		out = append(out, seed)
	}
	return out
}

func (w intake) path(rel string) string {
	return filepath.Join(w.folders[novels][model.RootInbox], rel)
}

// fog lays a book of two discs into the inbox.
func (w intake) fog(t *testing.T) {
	t.Helper()
	w.fogIn(t, fogFolder)
}

// fogIn lays it into a folder.
func (w intake) fogIn(t *testing.T, folder string) {
	t.Helper()
	for _, name := range []string{"CD1/2.mp3", "CD1/10.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.path(folder+"/"+name), model.Tags{"TITLE": {"part " + strings.TrimSuffix(filepath.Base(name), ".mp3")}, "ALBUM": {"Fog"}})
	}
	write(t, w.path(folder+"/cover.jpg"), string(testkit.Cover(t)))
	write(t, w.path(folder+"/CD1/._2.mp3"), "a Mac was here")
}

func (w intake) pass(t *testing.T) {
	t.Helper()
	if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
}

// idle waits until nothing is queued.
func (w intake) idle(t *testing.T) {
	t.Helper()
	drained(t, w.in.Queue)
}

// drained waits until a queue has done what is in it now.
func drained(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	done := make(chan struct{})
	if err := queue.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { close(done); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-done
	for queue.Busy("test", "") {
		time.Sleep(time.Millisecond)
	}
}

func (w intake) arrival(t *testing.T, folder string) books.Arrival {
	t.Helper()
	found, err := w.Arrival(folder)
	if err != nil {
		t.Fatalf("%s: %v", folder, err)
	}
	return found
}

// planned asks for the preview of a book and waits for it.
func (w intake) planned(t *testing.T, folder string, draft model.Book) books.Arrival {
	t.Helper()
	if err := w.AskPreview(folder, typed(draft)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	found := w.arrival(t, folder)
	if found.Failed != nil || found.Change == nil {
		t.Fatalf("%s: preview %v, %v", folder, found.Change, found.Failed)
	}
	return found
}

func (w intake) stored(t *testing.T, book books.Arrival) {
	t.Helper()
	if err := w.AskStore(book.Folder, book.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if _, err := w.Arrival(book.Folder); !errors.Is(err, books.ErrNoBook) {
		found, _ := w.Arrival(book.Folder)
		t.Fatalf("%s still waits: %v, %v", book.Folder, err, found.Failed)
	}
}

// tree lists the files and folders below a root of a library, with their sums.
func (w intake) tree(t *testing.T, library string, root model.Root) map[string]string {
	t.Helper()
	dir := w.folders[library][root]
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	out := map[string]string{}
	for path, sum := range testkit.Tree(t, dir) {
		if sum != "folder" && !strings.HasSuffix(path, ".lock") {
			out[strings.TrimPrefix(path, dir+"/")] = sum
		}
	}
	return out
}

func dies(t *testing.T, run func()) {
	t.Helper()
	defer func() {
		if recover() != testkit.Crash {
			t.Fatal("no crash")
		}
	}()
	run()
}

const (
	plays     = "plays"
	fogFolder = "auto/Audiobooks/Fog"
	fogShelf  = "Ann Lee/2020 - Fog {Bob Ray}"
)

func (j *joiner) Join(ctx context.Context, parts []ffmpeg.Part, chapters []model.Chapter, to string, progress func(time.Duration)) error {
	var names []string
	for _, part := range parts {
		names = append(names, part.Name)
	}
	j.calls, j.chapters = append(j.calls, names), chapters
	progress(time.Second)
	if j.do != nil {
		return j.do(ctx, to)
	}
	testkit.Audio(j.t, to, nil)
	return nil
}

// typed is a book entered by hand, each field.
func typed(b model.Book) books.Edits {
	out := books.Edits{books.FieldTitle: b.Title, books.FieldAuthors: strings.Join(b.Authors, model.PeopleSep), books.FieldNarrators: strings.Join(b.Narrators, model.PeopleSep), books.FieldSeries: "", books.FieldPart: "",
		books.FieldYear: b.Date, books.FieldSubtitle: b.Subtitle, books.FieldPublisher: b.Publisher, books.FieldASIN: b.ASIN, books.FieldLanguage: b.Language, books.FieldAbout: b.Description}
	if len(b.Series) > 0 {
		out[books.FieldSeries], out[books.FieldPart] = b.Series[0].Name, b.Series[0].Part
	}
	return out
}

// serving serves a queue until cut is called, which ends the program; over
// returns once that happened and nothing runs any more.
func serving(t *testing.T, queue *jobs.Queue) (cut, over func()) {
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
		case <-time.After(30 * time.Second):
			t.Fatal("the program does not end")
		}
	}
}

// unbegun asks while the queue is busy, then ends the program before that runs.
func unbegun(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	cut, over := serving(t, queue)
	began := make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
	cut()
	over()
}

// resumed restores a queue and waits until it has done everything.
func resumed(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	serving(t, queue)
	drained(t, queue)
}

func (w intake) noJobs(t *testing.T) {
	t.Helper()
	var n int
	if err := w.db.QueryRow("SELECT count(*) FROM jobs").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d jobs left, %v", n, err)
	}
}

// broke counts the kept jobs as begun three times without an end.
func broke(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec("UPDATE jobs SET tries = 3"); err != nil {
		t.Fatal(err)
	}
}

// audio is what a file names.
type audio struct{ album, author string }

// noise writes sound of changing loudness, so that a variable bit rate varies:
// loud for the first seconds, then silent.
func noise(t *testing.T, path string, seconds, loud string, options ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	source := "aevalsrc=if(lt(t\\," + loud + ")\\,random(0)\\,0):s=22050:d=" + seconds
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", source, "-metadata", "album=Fog", "-metadata", "artist=Ann Lee"}, options...)
	if out, err := exec.Command(ffmpeg.Program, append(args, path)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
}

// review names the originals of each group of the page.
func review(t *testing.T, s *originals.Service) string {
	t.Helper()
	found, err := s.Review()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, group := range []struct {
		name string
		list []originals.Match
	}{{"ready", found.Ready}, {"unchecked", found.Unchecked}, {"unsure", found.Unsure}, {"nobook", found.NoBook}, {"failed", found.Failed}} {
		for _, one := range group.list {
			out = append(out, group.name+" "+one.Name)
		}
	}
	return strings.Join(out, ", ")
}
