package books

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const (
	plays     = "plays"
	fogFolder = "auto/Audiobooks/Fog"
	fogShelf  = "Ann Lee/2020 - Fog {Bob Ray}"
)

var fogBook = model.Book{Title: "Fog", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob Ray"}, Date: "2020", ASIN: "B000000001", Description: "It is dark.",
	Subtitle: "A Novel", Publisher: "Fog House"}

// joiner makes an m4b of nothing but notes what it is asked for.
type joiner struct {
	t        *testing.T
	calls    [][]string // the parts, by their names as chapters
	chapters []model.Chapter
	do       func(ctx context.Context, to string) error // instead, or nil
}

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

// intake is two libraries with one inbox, trash and work folders of their own.
type intake struct {
	*Service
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
	var libraries []Library
	for name, inbox := range map[string]string{novels: "auto/Audiobooks", plays: "auto/AudioDrama"} {
		rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/%if{$year,$year - }$title%if{$narrator, {$narrator$}}/$title"}}})
		if err != nil {
			t.Fatal(err)
		}
		one := libraryOn(w.db, name, w.folders[name])
		one.Inbox, one.Paths, one.Changes = inbox, rules, w.changes[name]
		libraries = append(libraries, one)
	}
	queue := jobs.New()
	w.Service = New(libraries)
	w.UseInbox(Inbox{Waiting: repos.NewWaitingBooks(w.db), Queue: queue, Joiner: w.joiner})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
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

func (w intake) arrival(t *testing.T, folder string) Arrival {
	t.Helper()
	found, err := w.Arrival(folder)
	if err != nil {
		t.Fatalf("%s: %v", folder, err)
	}
	return found
}

// planned asks for the preview of a book and waits for it.
func (w intake) planned(t *testing.T, folder string, draft model.Book) Arrival {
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

func (w intake) stored(t *testing.T, book Arrival) {
	t.Helper()
	if err := w.AskStore(book.Folder, book.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if _, err := w.Arrival(book.Folder); !errors.Is(err, ErrNoBook) {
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

// trashed makes sure every file that was in the inbox is in the trash instead.
func (w intake) trashed(t *testing.T, inbox map[string]string) {
	t.Helper()
	trash := slices.Collect(maps.Values(w.tree(t, novels, model.RootTrash)))
	for name, sum := range inbox {
		if !slices.Contains(trash, sum) {
			t.Errorf("%s is not in the trash", name)
		}
	}
	if left := w.tree(t, novels, model.RootInbox); len(left) != 0 {
		t.Errorf("left %q", names(left))
	}
}

func names(tree map[string]string) string {
	return strings.Join(slices.Sorted(maps.Keys(tree)), "\n")
}

// Each folder below that of a library is one book of it, also when all its
// files lie deeper; what cannot be one book is told, and the music is left out.
func TestPassFindsBooks(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	for _, name := range []string{
		"auto/audiodrama/Sea/CD1/1.mp3", "auto/Audiobooks/Ready/x.m4b", "auto/Audiobooks/Two/a.m4b", "auto/Audiobooks/Two/b.m4b",
		"auto/Audiobooks/Both/a.m4b", "auto/Audiobooks/Both/more/1.mp3", "auto/Audiobooks/loose.m4b", "auto/Album/1.mp3", "auto/1.mp3", "preview/Audiobooks/x/1.mp3",
	} {
		testkit.Audio(t, w.path(name), nil)
	}
	if err := os.Rename(w.path("auto/Audiobooks/Ready/x.m4b"), w.path("auto/Audiobooks/Ready/x.M4B")); err != nil {
		t.Fatal(err)
	}
	write(t, w.path("auto/Audiobooks/Torn/1.m4a"), "no sound")
	write(t, w.path("auto/Audiobooks/Texts/desc.txt"), "nothing to hear")
	w.pass(t)

	arrivals, err := w.Arrivals()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range arrivals {
		got = append(got, a.Folder+" "+a.Library+" "+string(a.Problem))
	}
	want := []string{"auto/Audiobooks novels loose", "auto/Audiobooks/Both novels several", "auto/Audiobooks/Fog novels ", "auto/Audiobooks/Ready novels ",
		"auto/Audiobooks/Torn novels broken", "auto/Audiobooks/Two novels several", "auto/audiodrama/Sea plays ", "preview/Audiobooks/x novels "}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}

	fog := w.arrival(t, fogFolder)
	var files []string
	for _, file := range fog.Files {
		files = append(files, file.Name)
	}
	if order := []string{"CD1/2.mp3", "CD1/10.mp3", "CD2/1.mp3", "cover.jpg"}; !slices.Equal(files, order) || fog.Audio != 3 || !fog.Joins {
		t.Errorf("files %q, %d of them audio", files, fog.Audio)
	}
	// Nothing says who wrote it: "auto" did not.
	if fog.Title != "Fog" || fog.Authors != nil || w.arrival(t, "auto/audiodrama/Sea").Title != "Sea" {
		t.Errorf("read as %+v", fog.Book)
	}
	for _, folder := range []string{"auto/Audiobooks", "auto/Audiobooks/Two", "auto/Audiobooks/Both", "auto/Audiobooks/Torn"} {
		if err := w.AskPreview(folder, typed(fogBook)); !errors.Is(err, ErrProblem) {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

// A folder is read once nobody writes to it, and forgotten when it is gone;
// an inbox that is not mounted forgets nothing.
func TestPassFollowsInbox(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.in.Quiet = time.Hour
	if err := w.Pass(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		t.Errorf("read while it is written: %v", err)
	}
	w.in.Quiet = 0
	w.pass(t)
	w.planned(t, fogFolder, fogBook)

	auto, away := w.path("auto"), w.path("../away")
	if err := os.Rename(auto, away); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if found := w.arrival(t, fogFolder); found.Change == nil || found.Draft == nil {
		t.Error("not mounted, and forgotten")
	}
	if err := os.Rename(away, auto); err != nil {
		t.Fatal(err)
	}

	// Another file: the draft stays, the preview does not.
	testkit.Audio(t, w.path(fogFolder+"/CD2/2.mp3"), nil)
	w.pass(t)
	if found := w.arrival(t, fogFolder); found.Audio != 4 || found.Change != nil || found.Wanted().ASIN != fogBook.ASIN {
		t.Errorf("after a new file: %d files, preview %v, %+v", found.Audio, found.Change, found.Wanted())
	}
	if left := w.tree(t, novels, model.RootWork); len(left) != 0 {
		t.Errorf("the m4b of the old files stays: %q", names(left))
	}
	if err := os.RemoveAll(w.path(fogFolder)); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		t.Errorf("gone, but %v", err)
	}
}

// Several files become one m4b; until the owner says so nothing leaves the
// inbox. All of it lies in the trash then, and comes back.
func TestTakeInJoined(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	inbox := w.tree(t, novels, model.RootInbox)

	fog := w.planned(t, fogFolder, fogBook)
	if want := []string{"part 2", "part 10", "part 1"}; len(w.joiner.calls) != 1 || !slices.Equal(w.joiner.calls[0], want) || w.joiner.chapters != nil {
		t.Errorf("joined %q, %v", w.joiner.calls, w.joiner.chapters)
	}
	if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
		t.Error("a preview changed files")
	}
	// The next pass leaves alone what the preview needs.
	w.pass(t)
	w.stored(t, w.arrival(t, fogFolder))

	want := strings.Join([]string{fogShelf + "/Fog.m4b", fogShelf + "/cover.jpg", fogShelf + "/desc.txt", fogShelf + "/reader.txt"}, "\n")
	if got := names(w.tree(t, novels, model.RootLibrary)); got != want {
		t.Errorf("library\n%s", got)
	}
	w.trashed(t, inbox)
	scanned(t, w.Service, Result{Books: 1, Read: 1})
	if got := book(t, w.Service, fogShelf); got.Title != "Fog" || got.ASIN != fogBook.ASIN || got.Color == "" {
		t.Errorf("on the shelf: %+v", got.Book)
	}
	w.pass(t)
	if left := w.tree(t, novels, model.RootWork); len(left) != 0 {
		t.Errorf("work folder: %q", names(left))
	}

	if _, err := w.changes[novels].Undo(fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
		t.Error("the undo left something behind")
	}
	w.pass(t)
	w.stored(t, w.planned(t, fogFolder, fogBook))
}

// A finished m4b is not made again: its sound comes in as it is, and a field
// the owner emptied is empty in it.
func TestTakeInReady(t *testing.T) {
	w := newIntake(t)
	const folder = "auto/AudioDrama/Sea"
	testkit.Audio(t, w.path(folder+"/sea.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann Lee"}, "AUDIBLE_ASIN": {"B000000009"}, "COMMENT": {"Buy it!"}, "MOOD": {"mine"}})
	testkit.Pictures(t, w.path(folder+"/sea.m4b"), 1)
	w.pass(t)
	sea := w.arrival(t, folder)
	if sea.Joins || sea.ASIN != "B000000009" || sea.Description != "Buy it!" {
		t.Errorf("read %+v", sea.Book)
	}

	waits := func(ready int) {
		t.Helper()
		if got, err := w.Waiting(); err != nil || got.All != 1 || got.Ready != ready {
			t.Errorf("%+v wait, %v; want 1 with %d ready", got, err, ready)
		}
	}
	waits(0)
	plan := w.planned(t, folder, model.Book{Title: "Sea", Authors: []string{"Ann Lee"}})
	waits(1)
	w.stored(t, plan)
	if len(w.joiner.calls) != 0 {
		t.Error("a finished m4b was joined")
	}
	if got := names(w.tree(t, plays, model.RootLibrary)); got != "Ann Lee/Sea/Sea.m4b" {
		t.Errorf("library %q", got)
	}
	if len(w.tree(t, novels, model.RootLibrary)) != 0 {
		t.Error("the other library has it")
	}
	if _, err := w.Scan(context.Background(), plays, atOnce); err != nil {
		t.Fatal(err)
	}
	got, err := w.Book(plays, "Ann Lee/Sea")
	if err != nil || got.ASIN != "" || got.Description != "" || got.Color == "" {
		t.Errorf("on the shelf: %+v, %v", got.Book, err)
	}
}

// A cover that is only in a file that is joined is kept beside the m4b.
func TestCoverOfParts(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	if err := os.Remove(w.path(fogFolder + "/cover.jpg")); err != nil {
		t.Fatal(err)
	}
	testkit.Pictures(t, w.path(fogFolder+"/CD1/10.mp3"), 1)
	w.pass(t)
	w.stored(t, w.planned(t, fogFolder, fogBook))
	if got := names(w.tree(t, novels, model.RootLibrary)); !strings.Contains(got, fogShelf+"/cover.png") {
		t.Errorf("library\n%s", got)
	}
}

// What the owner enters is checked, not corrected; an older preview, a book
// that is there and one that nobody may write are refused.
func TestAskRefused(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	for name, change := range map[string]func(*model.Book){
		"no title":    func(b *model.Book) { b.Title = "" },
		"no author":   func(b *model.Book) { b.Authors = nil },
		"year":        func(b *model.Book) { b.Date = "20" },
		"ASIN":        func(b *model.Book) { b.ASIN = "b1" },
		"only a part": func(b *model.Book) { b.Series = []model.BookSeries{{Part: "2"}} },
	} {
		draft := fogBook
		change(&draft)
		if err := w.AskPreview(fogFolder, typed(draft)); !errors.Is(err, ErrDraft) {
			t.Errorf("%s: %v", name, err)
		}
	}

	old := w.planned(t, fogFolder, fogBook)
	other := fogBook
	other.Title = "Fog 2"
	now := w.planned(t, fogFolder, other)
	if err := w.AskStore(fogFolder, old.Change.ID); !errors.Is(err, ErrNoPlan) {
		t.Errorf("an older preview: %v", err)
	}
	if len(w.joiner.calls) != 1 {
		t.Errorf("joined %d times for one set of files", len(w.joiner.calls))
	}
	w.stored(t, now)
	scanned(t, w.Service, Result{Books: 1, Read: 1})

	// The same book once more.
	w.fog(t)
	w.pass(t)
	if err := w.AskPreview(fogFolder, typed(other)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	again := w.arrival(t, fogFolder)
	if !errors.Is(again.Failed, change.ErrTaken) || again.Change != nil {
		t.Errorf("the folder is taken: %v", again.Failed)
	}
	if want := []Twin{{Library: novels, Folder: "Ann Lee/2020 - Fog 2 {Bob Ray}"}}; !slices.Equal(again.Twins, want) {
		t.Errorf("the same ASIN: %v", again.Twins)
	}

	w.in.Queue = jobs.New() // not served: read_only
	if err := errors.Join(w.AskPreview(fogFolder, typed(fogBook))); !errors.Is(err, ErrReadOnly) {
		t.Errorf("preview: %v", err)
	}
	if err := w.AskStore(fogFolder, 1); !errors.Is(err, ErrReadOnly) {
		t.Errorf("store: %v", err)
	}
	if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Errorf("pass: %v", err)
	}
}

// Files that come, go or are damaged leave no preview; after the preview
// they stop the import, and all stays where it is.
func TestFilesChange(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	late := w.path(fogFolder + "/CD3/1.mp3")
	w.joiner.do = func(_ context.Context, to string) error {
		testkit.Audio(t, late, nil)
		testkit.Audio(t, to, nil)
		return nil
	}
	fails := func(when string, want error) {
		t.Helper()
		if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
			t.Fatal(err)
		}
		w.idle(t)
		if found := w.arrival(t, fogFolder); !errors.Is(found.Failed, want) || found.Change != nil {
			t.Errorf("%s: %v, preview %v", when, found.Failed, found.Change)
		}
	}
	fails("a file came while it was joined", ErrChanged)
	w.joiner.do = nil
	fails("a file came before", ErrChanged)

	w.pass(t)
	found := w.planned(t, fogFolder, fogBook)
	if err := os.Remove(late); err != nil {
		t.Fatal(err)
	}
	before := w.tree(t, novels, model.RootInbox)
	if err := w.AskStore(fogFolder, found.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if got := w.arrival(t, fogFolder); got.Failed == nil {
		t.Error("taken in without a file")
	}
	if !maps.Equal(w.tree(t, novels, model.RootInbox), before) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
		t.Error("a refused import moved files")
	}

	data, err := os.ReadFile(w.path(fogFolder + "/CD1/2.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, w.path(fogFolder+"/CD1/2.mp3"), string(data[:len(data)/2]))
	w.pass(t)
	fails("a file is cut", errDamaged)

	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/CD1/2.mp3"), nil)
	w.pass(t)
	fails("no ffmpeg", errNoJoiner)
}

// A joining the owner stops is no failure and leaves nothing to take in.
func TestStopPreview(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	started := make(chan struct{})
	w.joiner.do = func(ctx context.Context, _ string) error { close(started); <-ctx.Done(); return ctx.Err() }
	if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	<-started
	if now, err := w.Joining(fogFolder); err != nil || !now.Running || now.Total != percent {
		t.Errorf("while it runs: %+v, %v", now, err)
	}
	if err := w.AskPreview(fogFolder, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("a second preview: %v", err)
	}
	w.StopPreview(fogFolder)
	w.idle(t)
	if found := w.arrival(t, fogFolder); found.Failed != nil || found.Change != nil || found.Building {
		t.Errorf("stopped: %v, %v", found.Failed, found.Change)
	}
	if now, err := w.Joining(fogFolder); err != nil || now != (Progress{}) {
		t.Errorf("stopped: %+v, %v", now, err)
	}
	w.joiner.do = nil
	w.stored(t, w.planned(t, fogFolder, fogBook))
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

// The program dies while it joins, or before the preview is stored: half a
// file goes, a whole one is used again.
func TestCrashWhileBuilding(t *testing.T) {
	for _, whole := range []bool{false, true} {
		w := newIntake(t)
		w.fog(t)
		w.pass(t)
		inbox := w.tree(t, novels, model.RootInbox)
		w.joiner.do = func(_ context.Context, to string) error {
			write(t, filepath.Join(filepath.Dir(to), ".join-1/joined.aac"), "half")
			if whole {
				testkit.Audio(t, to, nil)
			}
			panic(testkit.Crash)
		}
		if err := w.Save(fogFolder, typed(fogBook)); err != nil {
			t.Fatal(err)
		}
		dies(t, func() { _ = w.preview(context.Background(), fogFolder, model.OriginOwner) })

		w.restart(t)
		w.pass(t)
		want := map[bool]int{false: 0, true: 1}[whole]
		if left := w.tree(t, novels, model.RootWork); len(left) != want {
			t.Errorf("whole %v: work folder %q", whole, names(left))
		}
		if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) {
			t.Errorf("whole %v: the inbox changed", whole)
		}
		w.joiner.do = nil
		w.stored(t, w.planned(t, fogFolder, w.arrival(t, fogFolder).Wanted()))
		if n := len(w.joiner.calls); n != 2-want {
			t.Errorf("whole %v: joined %d times", whole, n)
		}
	}
}

// steps of the import of fog: the m4b, its cover, two texts, five files to
// the trash.
const fogSteps = 9

// failing is a preview of fog and a writer that fails at one step of it.
func failing(t *testing.T, at int, how testkit.FailHow) (intake, Arrival) {
	t.Helper()
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	if n := len(fog.Change.Steps); n != fogSteps {
		t.Fatalf("%d steps", n)
	}
	folders := w.folders[novels]
	w.use(novels, &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: at, How: how})
	w.restart(t)
	return w, fog
}

// The program dies at each step of the import: the joined m4b stays until
// the next start has finished it, and every original is in the trash then.
func TestCrashWhileStoring(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range fogSteps {
			w, fog := failing(t, at, how)
			inbox, work := w.tree(t, novels, model.RootInbox), w.tree(t, novels, model.RootWork)
			dies(t, func() { _ = w.takeIn(fog, fog.Change.ID) })

			w.use(novels, apply.New(w.folders[novels], apply.Writable))
			w.restart(t)
			w.pass(t)
			if !maps.Equal(w.tree(t, novels, model.RootWork), work) {
				t.Errorf("crash %d at %d: the work folder lost what the change needs", how, at)
			}
			if err := w.changes[novels].Repair(); err != nil {
				t.Fatal(err)
			}
			w.pass(t)
			if left, err := w.Arrivals(); err != nil || len(left) != 0 || len(w.tree(t, novels, model.RootWork)) != 0 {
				t.Errorf("crash %d at %d: still waits: %v, %v", how, at, left, err)
			}
			if _, err := w.changes[novels].Undo(fog.Change.ID); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
				t.Errorf("crash %d at %d: not all came back", how, at)
			}
		}
	}
}

// A step that fails takes the import back and says so; a new preview uses
// the joined m4b again and says nothing of the old failure.
func TestStoreFails(t *testing.T) {
	for at := range fogSteps {
		w, fog := failing(t, at, testkit.FailError)
		inbox := w.tree(t, novels, model.RootInbox)
		if err := w.AskStore(fogFolder, fog.Change.ID); err != nil {
			t.Fatal(err)
		}
		w.idle(t)
		found := w.arrival(t, fogFolder)
		if !errors.Is(found.Failed, testkit.ErrFail) || found.Change != nil || found.Open != 0 {
			t.Errorf("at %d: %v, preview %v, open %d", at, found.Failed, found.Change, found.Open)
		}
		if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
			t.Errorf("at %d: not taken back", at)
		}
		w.pass(t)
		w.stored(t, w.planned(t, fogFolder, fogBook))
		if n := len(w.joiner.calls); n != 1 {
			t.Errorf("at %d: joined %d times", at, n)
		}
	}
}

// An import that is stuck keeps its joined m4b, and the page leads to it.
func TestStuckKeepsWork(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	if err := repos.NewChanges(w.db).Of(novels).SetState(fog.Change.ID, model.StateStuck, "in the way"); err != nil {
		t.Fatal(err)
	}
	if err := w.in.Waiting.Drop(fogFolder); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if len(w.tree(t, novels, model.RootWork)) != 1 {
		t.Error("the m4b is gone")
	}
	if err := w.in.Waiting.SetPlan(fogFolder, fog.Work, fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	if found := w.arrival(t, fogFolder); found.Open != fog.Change.ID || found.Change != nil {
		t.Errorf("open %d", found.Open)
	}
	if err := w.AskPreview(fogFolder, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("a preview over an open import: %v", err)
	}
}

// The program dies between the import and the list: the book is not offered
// again, and its m4b goes.
func TestCrashAfterStoring(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	if err := w.changes[novels].Apply(fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.restart(t)
	if err := w.AskStore(fogFolder, fog.Change.ID); !errors.Is(err, ErrNoPlan) {
		t.Errorf("twice: %v", err)
	}
	w.pass(t)
	if left, err := w.Arrivals(); err != nil || len(left) != 0 || len(w.tree(t, novels, model.RootWork)) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

// Chapters of the files stay; one without is a chapter itself. The driver
// wants the first at 0 and each after the one before.
func TestParts(t *testing.T) {
	list := []model.BookFile{{File: model.File{Name: "CD1/a.m4a"}}, {File: model.File{Name: "CD2/b.m4a"}}}
	b := build{book: model.WaitingBook{BookEntry: model.BookEntry{Book: model.Book{Title: "Fog"}, Audio: 2, Files: list,
		Chapters: []model.Chapter{{Start: time.Second, Title: "One"}, {Start: time.Second + 10, Title: "Same"}, {Start: 5 * time.Second, Title: "Two"}}}}}
	parts, chapters := b.parts()
	want := []model.Chapter{{Title: "Fog"}, {Start: time.Second, Title: "One"}, {Start: 5 * time.Second, Title: "Two"}}
	if !slices.Equal(chapters, want) || parts[1].Name != "b.m4a" {
		t.Errorf("%v %v", parts, chapters)
	}
	first := b.key(parts, chapters)
	if b.key(parts, want[:2]) == first || b.key([]ffmpeg.Part{parts[1], parts[0]}, chapters) == first {
		t.Error("another m4b has the same name")
	}
}

// With ffmpeg itself: real files of two kinds become a book with a chapter
// for each.
func TestTakeInWithFFmpeg(t *testing.T) {
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	w := newIntake(t)
	w.UseChapters(program)
	w.in.Joiner = program
	w.fog(t)
	testkit.Audio(t, w.path(fogFolder+"/CD2/2.flac"), model.Tags{"TITLE": {"The end"}})
	w.pass(t)
	w.stored(t, w.planned(t, fogFolder, fogBook))
	scanned(t, w.Service, Result{Books: 1, Read: 1})
	if got := titlesOf(book(t, w.Service, fogShelf).Chapters); got != "part 2|part 10|part 1|The end" {
		t.Errorf("chapters %q", got)
	}
}

// A title may begin with dots; only what a Mac leaves beside a file is no
// part of a book.
func TestInboxDottedTitle(t *testing.T) {
	w := newIntake(t)
	const folder = "auto/Audiobooks/Ewig"
	testkit.Audio(t, w.path(folder+"/...und ewig.m4b"), model.Tags{"ALBUM": {"...und ewig"}})
	write(t, w.path(folder+"/._...und ewig.m4b"), "a Mac was here")
	w.pass(t)
	if found, err := w.Arrival(folder); err != nil || found.Audio != 1 || found.Problem != "" {
		t.Errorf("got %d audio files, problem %q, %v", found.Audio, found.Problem, err)
	}
}
