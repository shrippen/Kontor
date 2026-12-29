package web_test

import (
	"cmp"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// sides are a library of music and one of audiobooks behind the same pages.
type sides struct {
	t            *testing.T
	music, shelf files.Folders
	lib          *library.Service
	novels       *books.Service
	albums       *repos.Albums
	spines       *repos.Books
	runs         *jobs.Queue // of the runs that change books
}

var errGone = errors.New("gone")

// read scans one side, or has the scan fail with end before it looks.
func (s sides) read(end error) {
	_, err := s.lib.ScanWithin(context.WithoutCancel(s.t.Context()), func(scan func() error) error { return cmp.Or(end, scan()) })
	if !errors.Is(err, end) {
		s.t.Error(err)
	}
}

func (s sides) readBooks(end error) {
	_, err := s.novels.Scan(context.WithoutCancel(s.t.Context()), "Novels", func(look func() error) error {
		if end != nil {
			return end
		}
		return look()
	})
	if !errors.Is(err, end) {
		s.t.Error(err)
	}
}

// file writes into a library.
func (s sides) file(to files.Folders, name, content string) {
	full := filepath.Join(to[model.RootLibrary], name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// audio is a silent file that can be read, with no tag amiss in a book.
func (s sides) audio(to files.Folders, name string) {
	testkit.Audio(s.t, filepath.Join(to[model.RootLibrary], name), model.Tags{
		model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagArtist: {"Ann"}, model.TagTitle: {"Fog"}, "ASIN": {"B01"},
	})
}

// dangling is a file that is listed but cannot be read.
func (s sides) dangling(to files.Folders, name string) {
	if err := os.Symlink("nowhere", filepath.Join(to[model.RootLibrary], name)); err != nil {
		s.t.Fatal(err)
	}
}

// stall starts a scan of a new folder that does not end before the test does: it
// waits where changes are kept off (change.Alone), once run has looked. Pages
// are not kept waiting.
func (s sides) stall(to files.Folders, folder string, scan func(within func(run func() error) error) error) {
	s.audio(to, folder+"/1.m4a")
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		err := scan(func(run func() error) error {
			err := run()
			close(held)
			<-release
			return err
		})
		if err != nil {
			s.t.Error(err)
		}
	}()
	s.t.Cleanup(func() {
		close(release)
		<-done
	})
	select {
	case <-held:
	case <-time.After(writesWait):
		s.t.Fatal("the scan never got to the new folder")
	}
}

// foldersPages list files and folders by their names alone.
const foldersPages = "/wartung/ordner"

// musicOnly are the other pages that may say that there is nothing, each with
// how it says so. They know of the music alone.
var musicOnly = map[string]string{
	"/wartung/ordner?zeige=fremde": "Nichts gefunden",
	"/wartung/ordner?zeige=leere":  "Nichts gefunden",
	"/wartung/eintraege":           "nirgends so",
}

// carePage is where a library of audiobooks says what of it is not known.
const carePage = "/hoerbuecher/Novels/wartung"

// move has a run put the one misplaced book right, and waits for its end.
func (s sides) move() {
	s.audio(s.shelf, "Lost/Fog.m4b")
	s.file(s.shelf, "Lost/cover.jpg", string(testkit.Cover(s.t)))
	musicRead(s)

	var picks []bookcare.Pick
	s.await(func() bool { // Kontor looks around the book first
		list, err := careOf(s.t, s.novels).Folders("Novels")
		if err != nil {
			s.t.Fatal(err)
		}
		for _, fix := range list.Fixes {
			picks = append(picks, fix.Pick)
		}
		return len(picks) > 0
	})
	if err := careOf(s.t, s.novels).AskFolders("Novels", picks); err != nil {
		s.t.Fatal(err)
	}
	s.awaitRun()
}

// takeBack asks for the move to be taken back.
func (s sides) takeBack() {
	if err := careOf(s.t, s.novels).AskBack("Novels", 1); err != nil {
		s.t.Fatal(err)
	}
}

// hold keeps the runs asked for from now on waiting until the test ends.
func (s sides) hold() {
	ctx := s.t.Context() // ends before the cleanups
	if err := s.runs.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { <-ctx.Done(); return nil }}); err != nil {
		s.t.Fatal(err)
	}
}

func (s sides) awaitRun() {
	s.await(func() bool {
		now, err := careOf(s.t, s.novels).Fixing("Novels")
		if err != nil {
			s.t.Fatal(err)
		}
		return !now.Running
	})
}

func (s sides) await(done func() bool) {
	for end := time.Now().Add(writesWait); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal("the books never got there")
		}
	}
}

// gapCase is one cause that keeps a library from being known in full.
type gapCase struct {
	name   string
	do     func(sides)
	at     string // the page that says why
	says   string // why, "" when all is known
	listed bool   // findings are there, so /wartung says neither
	unread bool   // only a file could not be read: the lists of names are whole
}

// musicRead reads both sides, the start of most cases.
func musicRead(s sides) { s.read(nil); s.readBooks(nil) }

// gapCases has one row for each cause and kind of library.
func gapCases() []gapCase {
	return []gapCase{
		{name: "all read", do: musicRead, at: "/wartung"},

		{name: "music never read", do: func(s sides) { s.readBooks(nil) }, at: "/wartung", says: "Die Musik ist noch nicht ganz eingelesen."},
		{name: "music failed", do: func(s sides) { musicRead(s); s.read(errGone) }, at: "/wartung", says: `<code class="break">gone</code>`},
		{name: "music shut", do: func(s sides) {
			musicRead(s)
			if err := s.albums.SetShut(model.Shut{"Ann/Sea"}); err != nil {
				s.t.Fatal(err)
			}
		}, at: "/wartung", says: "<code>Ann/Sea</code>"},
		{name: "music damaged", do: func(s sides) { s.file(s.music, "Ann/Fog/1.flac", "broken"); musicRead(s) }, at: "/wartung",
			says: `Noch nicht ganz gelesene Alben: 1<`, listed: true, unread: true},
		{name: "music cover unreadable", do: func(s sides) {
			s.audio(s.music, "Ann/Fog/1.flac")
			s.dangling(s.music, "Ann/Fog/cover.jpg")
			musicRead(s)
		}, at: "/wartung", says: `<a href="/album/Ann/Fog">Ann/Fog</a>`, listed: true, unread: true},
		{name: "music still reading", do: func(s sides) {
			musicRead(s)
			s.stall(s.music, "Ann/Fog", func(within func(func() error) error) error {
				_, err := s.lib.ScanWithin(context.WithoutCancel(s.t.Context()), func(run func() error) error {
					// The scan has stored the new album by now; one still reading has not.
					return within(func() error { return cmp.Or(run(), s.albums.Drop([]string{"Ann/Fog"})) })
				})
				return err
			})
		}, at: "/wartung", says: "Die Musik ist noch nicht ganz eingelesen."},

		{name: "books never read", do: func(s sides) { s.read(nil) }, at: carePage, says: "noch nicht alle Ordner"},
		{name: "books failed", do: func(s sides) { musicRead(s); s.readBooks(errGone) }, at: carePage, says: `<code class="break">gone</code>`},
		{name: "books shut", do: func(s sides) {
			musicRead(s)
			if err := s.spines.SetShut(model.Shut{"Ann/Sea"}); err != nil {
				s.t.Fatal(err)
			}
		}, at: carePage, says: "<code>Ann/Sea</code>"},
		{name: "books damaged", do: func(s sides) { s.file(s.shelf, "Ann/Fog/Fog.m4b", "broken"); musicRead(s) }, at: carePage,
			says: `<a href="/hoerbuecher/Novels/buch/Ann/Fog">Ann/Fog</a>`},
		{name: "books desc.txt unreadable", do: func(s sides) {
			s.audio(s.shelf, "Ann/Fog/Fog.m4b")
			s.file(s.shelf, "Ann/Fog/cover.jpg", string(testkit.Cover(s.t)))
			s.dangling(s.shelf, "Ann/Fog/desc.txt")
			musicRead(s)
		}, at: carePage, says: "Noch nicht ganz gelesene Bücher: 1<"},
		{name: "books still reading", do: func(s sides) {
			musicRead(s)
			s.stall(s.shelf, "Ann/Fog", func(within func(func() error) error) error {
				_, err := s.novels.Scan(context.WithoutCancel(s.t.Context()), "Novels", within)
				return err
			})
		}, at: carePage, says: "noch nicht alle Ordner"},
		{name: "books moved and read", do: func(s sides) { s.move(); s.readBooks(nil) }, at: "/wartung"},
		{name: "books taken back, not read", do: func(s sides) { s.move(); s.readBooks(nil); s.takeBack(); s.awaitRun() }, at: carePage,
			says: "Kontor liest die geänderten Bücher gerade neu ein."},
		{name: "books being taken back", do: func(s sides) { s.move(); s.readBooks(nil); s.hold(); s.takeBack() }, at: carePage,
			says: `data-scan="/hoerbuecher/Novels/wartung/stand"`},
	}
}

// newSides serves the pages over two empty libraries that nothing has read.
func newSides(t *testing.T) (sides, *httptest.Server) {
	t.Helper()
	d := testkit.Database(t)
	s := sides{t: t, music: testkit.Folders(t), shelf: testkit.Folders(t), albums: repos.NewAlbums(d), spines: repos.NewBooks(d, "Novels")}
	changes := change.New(repos.NewChanges(d).Of("Novels"), repos.NewMark(d).Of("Novels"), apply.New(s.shelf, apply.Writable), s.shelf)
	if err := (change.Libraries{"Novels": changes}).Adopt("Novels"); err != nil {
		t.Fatal(err)
	}
	s.novels = books.New([]books.Library{{Name: "Novels", Folders: s.shelf, Books: s.spines, Marks: repos.NewMark(d).Of("Novels"), Paths: bookRules(), Changes: changes}})
	looks := jobs.New()
	s.runs = jobs.New()
	s.novels.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(d), Queue: jobs.New(), Fixes: s.runs, Looks: looks})
	work(t, s.runs, looks)
	careOf(t, s.novels) // before the first scan, as in the program
	keep(t, bookServices, d, s.novels)
	s.lib = library.New(s.albums, repos.NewMark(d), s.music, rules(t))
	server, in := serveInbox(t, d, s.lib, s.music, nil)
	keep(t, inboxes, server, in)
	return s, server
}

// checkLists looks at the other pages: they say that there is nothing only
// while they can know it.
func (one gapCase) checkLists(t *testing.T, server *httptest.Server) {
	t.Helper()
	for path, nothing := range musicOnly {
		_, body := get(t, server, path, "de")
		known := one.says == "" || one.at == carePage || one.unread && strings.HasPrefix(path, foldersPages)
		if strings.Contains(body, nothing) != known {
			t.Errorf("%s: %q is there: %v", path, nothing, !known)
		}
	}
}

// check looks at what the pages say of the case.
func (one gapCase) check(t *testing.T, server *httptest.Server) {
	t.Helper()
	_, upkeep := get(t, server, "/wartung", "de")
	one.checkLists(t, server)
	_, why := get(t, server, one.at, "de")
	if one.says == "" {
		if !strings.Contains(upkeep, "Nichts zu tun") || strings.Contains(upkeep, "Noch nicht alles eingelesen") {
			t.Errorf("all is known, but /wartung does not say there is nothing to do:\n%s", upkeep)
		}
		return
	}
	if strings.Contains(upkeep, "Nichts zu tun") || strings.Contains(why, "ist nichts zu tun") {
		t.Errorf("nothing to do, says a page:\n%s\n%s", upkeep, why)
	}
	if !strings.Contains(why, one.says) {
		t.Errorf("%s: no %q in\n%s", one.at, one.says, why)
	}

	link := `href="#grund">Zum Grund</a>`
	if one.at == carePage {
		link = `href="` + carePage + `">Novels</a>`
	} else if !strings.Contains(why, `<section id="grund">`) {
		t.Error("the button leads nowhere")
	}
	if !one.listed && !strings.Contains(upkeep, link) {
		t.Errorf("/wartung: no %q in\n%s", link, upkeep)
	}
}

// Whatever keeps a library from being known in full, no page says that there is
// nothing to do, and the maintenance leads to where the reason stands.
func TestGapPages(t *testing.T) {
	for _, one := range gapCases() {
		t.Run(one.name, func(t *testing.T) {
			s, server := newSides(t)
			one.do(s)
			one.check(t, server)
		})
	}
}
