package web_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// turnSides is what one case of the table may change.
type turnSides struct {
	t       *testing.T
	d       *sql.DB
	folders files.Folders
	server  *httptest.Server
	in      *inbox.Service
}

// change stores an import of the folder in this state.
func (s turnSides) change(folder string, state model.ChangeState) {
	s.t.Helper()
	from := model.Place{Root: model.RootInbox, Rel: folder + "/1.flac"}
	_, err := repos.NewChanges(s.d).Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: state,
		Title: "x", Folder: "Ann/X", Created: time.Now(), Steps: []model.Step{
			{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: "Ann/X/1.flac"}},
			{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "1.flac"}},
		}})
	if err != nil {
		s.t.Fatal(err)
	}
}

// What the start page says of one folder.
const (
	saysReady   = "1 bereit"
	saysWorking = "1 in Arbeit"
	saysOpen    = "1 braucht dich"
)

// turn is one state of a folder of music and what is expected of it.
type turn struct {
	name string
	row  model.Found
	set  func(turnSides)
	says string
	has  []string
}

// turns are the states of a folder of music.
func turns() []turn {
	now := time.Now()
	found := func(folder string, change ...func(*model.Found)) model.Found {
		f := model.Found{Folder: folder, Searched: now, Tries: 1, Damaged: []model.Damaged{}, Misnamed: []model.Misnamed{}}
		for _, do := range change {
			do(&f)
		}
		return f
	}
	tries := func(n int) func(*model.Found) { return func(f *model.Found) { f.Tries = n } }
	problem := func(why model.FolderProblem) func(*model.Found) { return func(f *model.Found) { f.Problem = why } }
	matches := func(percent ...float64) func(*model.Found) {
		return func(f *model.Found) {
			for _, p := range percent {
				f.Candidates = append(f.Candidates, model.Candidate{ReleaseID: "rel", Title: "Sea", Artist: "Bo", Match: p})
			}
		}
	}
	mixed := func(f *model.Found) {
		f.Albums = []model.Group{{Name: "Fog", Tracks: 1, Files: "1.flac"}, {Name: "Sea", Tracks: 1, Files: "2.flac"}}
	}
	damaged := func(f *model.Found) { f.Damaged = []model.Damaged{{File: "1.flac", What: "short"}} }

	const hint, hung = "Kontor sucht mit Album und Künstler aus den Dateien", "Noch nicht zu Ende. Arbeitet gerade kein Kontor-Befehl daran,"
	return []turn{
		{name: "preview, first search to come", row: found("preview/x", tries(0)), says: saysWorking},
		{name: "preview, nothing found", row: found("preview/x"), says: saysOpen, has: []string{"Nichts gefunden", hint}},
		{name: "preview, sure", row: found("preview/x", matches(99)), says: saysOpen, has: []string{">sicher</span>"}},
		{name: "preview, two unsure", row: found("preview/x", matches(80, 70)), says: saysOpen, has: []string{">wählen</span>"}},
		{name: "preview planned", row: found("preview/x", matches(80)), says: saysReady,
			set: func(s turnSides) { s.change("preview/x", model.StatePlanned) }},

		{name: "auto, sure", row: found("auto/x", matches(99)), says: saysWorking, has: []string{">sicher</span>"}},
		{name: "auto, unsure", row: found("auto/x", matches(80)), says: saysOpen, has: []string{">prüfen</span>"}},
		{name: "auto, sure and damaged", row: found("auto/x", matches(99), damaged), says: saysOpen, has: []string{"1.flac"}},
		{name: "auto, sure and several albums", row: found("auto/x", matches(99), mixed), says: saysOpen, has: []string{"Mehrere Alben"}},
		{name: "auto, sure, the library not readable", row: found("auto/x", matches(99)), says: saysOpen,
			set: func(s turnSides) {
				if err := repos.NewAlbums(s.d).SetShut(model.Shut{"Ann/Sea"}); err != nil {
					s.t.Fatal(err)
				}
			}, has: []string{"Ordner der Bibliothek sind nicht lesbar"}},

		{name: "prepare, next search to come", row: found("prepare/x"), says: saysWorking, has: []string{"Nächste Suche:"}},
		// The server of a test waits twice, the last wait repeats from then on.
		{name: "prepare, the last wait repeats from here", row: found("prepare/x", tries(2)), says: saysOpen, has: []string{"Nichts gefunden", hint}},
		{name: "prepare, two unsure", row: found("prepare/x", matches(80, 70)), says: saysOpen, has: []string{">wählen</span>"}},
		{name: "prepare, several albums", row: found("prepare/x", mixed), says: saysOpen, has: []string{"Mehrere Alben", ">Teilen</button>"}},
		{name: "prepare, no names", row: found("prepare/x", tries(2), problem(model.FolderProblem{Kind: model.ProblemNameless})), says: saysOpen, has: []string{">Problem</span>"}},
		{name: "prepare, damaged", row: found("prepare/x", damaged), says: saysOpen, has: []string{"1.flac"}},
		{name: "prepare, sure", row: found("prepare/x", matches(99)), says: saysOpen, has: []string{">sicher</span>"}},
		{name: "prepare, moved here", row: found("prepare/x", tries(0)), says: saysWorking},
		{name: "prepare, first search after unsure ones", row: found("prepare/x", tries(0), matches(80)), says: saysOpen},

		{name: "bootleg", row: found("bootleg/x", tries(0)), says: saysOpen, has: []string{"Bootleg"}},
		{name: "shut folder", row: found("preview/x", problem(model.FolderProblem{Kind: model.ProblemShut, File: "preview/x"})), says: saysOpen, has: []string{"nicht hineinsehen"}},
		{name: "pipe in the folder", row: found("preview/x", problem(model.FolderProblem{Kind: model.ProblemOdd, File: "02.flac"})), says: saysOpen, has: []string{"02.flac ist keine gewöhnliche Datei"}},

		{name: "import running, nobody at it", row: found("auto/x", matches(99)), says: saysOpen,
			set: func(s turnSides) { s.change("auto/x", model.StateRunning) }, has: []string{">in Arbeit</span>", hung}},
		{name: "taking back failed on the disk", row: found("auto/x", matches(99), problem(model.FolderProblem{Kind: model.ProblemImport, Text: "input/output error"})), says: saysOpen,
			set: func(s turnSides) { s.change("auto/x", model.StateReverting) }, has: []string{"input/output error", hung}},
		{name: "import stuck", row: found("auto/x", matches(99)), says: saysOpen,
			set: func(s turnSides) { s.change("auto/x", model.StateStuck) }, has: []string{"hängt, siehe Verlauf"}},
		{name: "import failed", row: found("auto/x", matches(99)), says: saysOpen,
			set: func(s turnSides) { s.change("auto/x", model.StateFailed) }, has: []string{"Import fehlgeschlagen"}},
		{name: "import undone", row: found("auto/x", matches(99)), says: saysOpen,
			set: func(s turnSides) { s.change("auto/x", model.StateUndone) }, has: []string{"zurückgenommen"}},
	}
}

// Whose turn each state of a folder of music is: the tile, what its row says, and
// the button to store it, which only a ready one has. In doubt it is the owner's.
func TestInboxTurn(t *testing.T) {
	for _, c := range turns() {
		t.Run(c.name, func(t *testing.T) {
			s := turnCase(t)
			if c.set != nil {
				c.set(s)
			}
			if err := repos.NewMatches(s.d).Set(c.row); err != nil {
				t.Fatal(err)
			}
			get(t, s.server, "/eingang", "de") // has the library looked at
			tileSays(t, s.server, c.says)
			_, body := get(t, s.server, "/eingang", "de")
			for _, want := range c.has {
				if !strings.Contains(body, want) {
					t.Errorf("no %q", want)
				}
			}
			if button := strings.Contains(body, storeForm); button != (c.says == saysReady) {
				t.Errorf("a button to store: %v", button)
			}
		})
	}
}

func turnCase(t *testing.T) turnSides {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	served(t, in)
	return turnSides{t, d, folders, server, in}
}

// A library that is empty and was not adopted yet takes nothing in by itself: the
// inbox page says so, with the command, and the album is the owner's.
func TestInboxNewLibrary(t *testing.T) {
	s := turnCase(t)
	// The server of a test adopts its library: forget that.
	if _, err := s.d.Exec("DELETE FROM meta WHERE name = 'library'"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.folders[model.RootLibrary], ".kontor-library")); err != nil {
		t.Fatal(err)
	}

	// A bootleg is listed without MusicBrainz; moved to auto with a sure
	// release it is what a search of auto would have left.
	testkit.Album(t, s.folders, "bootleg/x", ".flac", 1)
	pass := func() {
		if err := s.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.AlsoImport); err != nil && !errors.Is(err, change.ErrNewLibrary) {
			t.Fatal(err)
		}
	}
	pass()
	matches := repos.NewMatches(s.d)
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	row := all["bootleg/x"]
	row.Folder, row.Albums = "auto/x", []model.Group{}
	row.Candidates = []model.Candidate{{ReleaseID: "rel", Title: "Sea", Artist: "Bo", Match: 99}}
	lane := s.folders[model.RootInbox]
	if err := os.MkdirAll(filepath.Join(lane, "auto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(lane, "bootleg/x"), filepath.Join(lane, "auto/x")); err != nil {
		t.Fatal(err)
	}
	if err := matches.Set(row); err != nil {
		t.Fatal(err)
	}
	pass()

	tileSays(t, s.server, saysOpen)
	defer func() {
		// Once adopted, showing the page is enough to have it asked again.
		if err := libraries[s.in].Adopt(model.MusicLibrary); err != nil {
			t.Fatal(err)
		}
		noteGone(t, s, "noch nicht bestätigt")
		tileSays(t, s.server, saysWorking)
	}()
	for lang, want := range map[string][]string{
		"de": {"Die Bibliothek ist leer und noch nicht bestätigt", "<code>kontor adopt</code>", "Nicht von selbst:"},
		"en": {"The library is empty and not confirmed yet", "<code>kontor adopt</code>", "Not by itself:"},
	} {
		_, body := get(t, s.server, "/eingang", lang)
		for _, part := range want {
			if !strings.Contains(body, part) {
				t.Errorf("%s: no %q in\n%s", lang, part, body)
			}
		}
	}
}

// noteGone waits until a look at the inbox page no longer shows the note; no pass runs
// meanwhile.
func noteGone(t *testing.T, s turnSides, note string) {
	t.Helper()
	var body string
	for end := time.Now().Add(writesWait); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, s.server, "/eingang", "de"); !strings.Contains(body, note) {
			return
		}
	}
	t.Errorf("still %q", note)
}

// Kontor does not search in a lane it may not look into: what was moved there is
// the owner's.
func TestInboxShutLane(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s := turnCase(t)
		testkit.Album(t, s.folders, "preview/x", ".flac", 1)
		if err := repos.NewMatches(s.d).Set(model.Found{Folder: "preview/x", Searched: time.Now()}); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, filepath.Join(s.folders[model.RootInbox], "preview"))
		if err := s.in.Pass(context.Background(), time.Now(), inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
		tileSays(t, s.server, saysOpen)
	})
}

// A preview is not ready while Kontor knows that the library takes nothing in.
func TestInboxReadyRefused(t *testing.T) {
	s := turnCase(t)
	testkit.Album(t, s.folders, "bootleg/x", ".flac", 1)
	pass := func() {
		// The pass says what keeps it from storing; the page is asked for that.
		_ = s.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.AlsoImport)
	}
	pass()
	matches := repos.NewMatches(s.d)
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	row := all["bootleg/x"]
	row.Searched = time.Now().Add(-time.Hour)
	if err := matches.Set(row); err != nil {
		t.Fatal(err)
	}
	s.change("bootleg/x", model.StatePlanned)
	get(t, s.server, "/eingang", "de") // has the library looked at
	tileSays(t, s.server, saysReady)

	library := s.folders[model.RootLibrary]
	if err := os.Rename(library, library+".away"); err != nil {
		t.Fatal(err)
	}
	pass()
	tileSays(t, s.server, saysOpen)
	_, body := get(t, s.server, "/eingang", "de")
	if strings.Contains(body, storeForm) || !strings.Contains(body, "Nicht einzulagern,") {
		t.Errorf("still to be stored:\n%s", body)
	}

	if err := os.Rename(library+".away", library); err != nil {
		t.Fatal(err)
	}
	pass()
	tileSays(t, s.server, saysReady)
}

// An inbox that cannot be read holds up every search: the page says so.
func TestInboxUnreadable(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s := turnCase(t)
		if err := repos.NewMatches(s.d).Set(model.Found{Folder: "prepare/x", Searched: time.Now(), Tries: 1}); err != nil {
			t.Fatal(err)
		}
		tileSays(t, s.server, saysWorking)
		testkit.Close(t, s.folders[model.RootInbox])
		if err := s.in.Pass(context.Background(), time.Now(), inbox.OnlySearch); err == nil {
			t.Fatal("no error")
		}
		tileSays(t, s.server, saysOpen)
		_, body := get(t, s.server, "/eingang", "de")
		if !strings.Contains(body, "Kontor kann den Eingang nicht durchsehen:") {
			t.Errorf("not told:\n%s", body)
		}
		if err := os.Chmod(s.folders[model.RootInbox], 0o755); err != nil {
			t.Fatal(err)
		}
		noteGone(t, s, "nicht durchsehen")
	})
}

// Until one look at the library succeeded since the start, no preview is ready:
// nobody knows yet whether it can be stored.
func TestInboxUnchecked(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		d := testkit.Database(t)
		folders := testkit.Folders(t)
		server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
		// Not served: no look at the library of the test.
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { queues[in].Serve(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
		until(t, in.Writes)
		s := turnSides{t, d, folders, server, in}

		testkit.Album(t, folders, "preview/x", ".flac", 1)
		s.change("preview/x", model.StatePlanned)
		if err := repos.NewMatches(d).Set(model.Found{Folder: "preview/x", Searched: time.Now().Add(-time.Hour), Tries: 1}); err != nil {
			t.Fatal(err)
		}
		unlock, err := apply.New(folders, apply.Writable).Lock()
		if err != nil {
			t.Fatal(err)
		}
		release := sync.OnceFunc(unlock)
		t.Cleanup(release)
		shut := folders[model.RootLibrary]
		t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
		if err := os.Chmod(shut, 0o555); err != nil {
			t.Fatal(err)
		}

		tileSays(t, server, saysOpen)
		_, body := get(t, server, "/eingang", "de")
		if strings.Contains(body, storeForm) || !strings.Contains(body, "Noch nicht geprüft") {
			t.Errorf("to be stored unseen:\n%s", body)
		}
	})
}

// Only what came from reading the inbox is taken back by reading it.
func TestInboxStillStalled(t *testing.T) {
	s := turnCase(t)
	testkit.Album(t, s.folders, "bootleg/x", ".flac", 1)
	if _, err := s.d.Exec("CREATE TRIGGER full BEFORE INSERT ON matches BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err == nil {
		t.Fatal("no error")
	}

	const note = "database or disk is full"
	get(t, s.server, "/eingang", "de") // asks for another look
	s.idle()
	if _, body := get(t, s.server, "/eingang", "de"); !strings.Contains(body, note) {
		t.Errorf("the note is gone:\n%s", body)
	}
}

// An inbox without its disk is said on the page, once, not shown as empty.
func TestInboxAwaySaid(t *testing.T) {
	s := turnCase(t)
	testkit.Album(t, s.folders, "preview/x", ".flac", 1)
	s.change("preview/x", model.StatePlanned)
	if err := repos.NewMatches(s.d).Set(model.Found{Folder: "preview/x", Tries: 1}); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewMark(s.d).Inbox().Set("another disk"); err != nil {
		t.Fatal(err)
	}
	if err := s.in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err == nil {
		t.Fatal("no error")
	}

	get(t, s.server, "/eingang", "de") // asks for another look
	s.idle()
	if _, body := get(t, s.server, "/eingang", "de"); strings.Count(body, "nicht der Eingang, den Kontor kennt") != 1 || !strings.Contains(body, "preview/x") {
		t.Errorf("not said once, or the album is gone:\n%s", body)
	}
}

// idle waits until the queue has done what was asked before.
func (s turnSides) idle() {
	s.t.Helper()
	looked := make(chan struct{})
	if err := queues[s.in].Add(jobs.Job{Kind: "test", Run: func(context.Context) error { close(looked); return nil }}); err != nil {
		s.t.Fatal(err)
	}
	<-looked
}

// Nor does the page then call an inbox empty that shows nothing.
func TestInboxAwayNotEmpty(t *testing.T) {
	s := turnCase(t)
	if err := repos.NewMark(s.d).Inbox().Set("another disk"); err != nil {
		t.Fatal(err)
	}
	if err := s.in.Pass(context.Background(), time.Now(), inbox.OnlySearch); err == nil {
		t.Fatal("no error")
	}
	if _, body := get(t, s.server, "/eingang", "de"); strings.Contains(body, "noch kein Ordner") || !strings.Contains(body, "nicht der Eingang, den Kontor kennt") {
		t.Errorf("called empty:\n%s", body)
	}
}
