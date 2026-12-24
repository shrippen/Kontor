package web_test

import (
	"cmp"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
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

// stall starts a scan that hangs on the cover of a new folder, until the test ends.
func (s sides) stall(to files.Folders, folder string, scan func(), runs func() bool) {
	s.audio(to, folder+"/1.m4a")
	cover := filepath.Join(to[model.RootLibrary], folder, "cover.jpg")
	if err := syscall.Mkfifo(cover, 0o644); err != nil {
		s.t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		scan()
	}()
	s.t.Cleanup(func() {
		pipe, err := os.OpenFile(cover, os.O_WRONLY, 0) // waits for the reader
		if err != nil {
			s.t.Error(err)
			return
		}
		pipe.Close()
		<-done
	})
	for end := time.Now().Add(writesWait); !runs(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatal("the scan never got to the new folder")
		}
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
		{name: "music failed", do: func(s sides) { musicRead(s); s.read(errGone) }, at: "/wartung", says: "Einlesen gescheitert: gone"},
		{name: "music shut", do: func(s sides) {
			musicRead(s)
			if err := s.albums.SetShut(model.Shut{"Ann/Sea"}); err != nil {
				s.t.Fatal(err)
			}
		}, at: "/wartung", says: "<code>Ann/Sea</code>"},
		{name: "music damaged", do: func(s sides) { s.file(s.music, "Ann/Fog/1.flac", "broken"); musicRead(s) }, at: "/wartung",
			says: `Noch nicht ganz gelesene Alben: 1.`, listed: true, unread: true},
		{name: "music cover unreadable", do: func(s sides) {
			s.audio(s.music, "Ann/Fog/1.flac")
			s.dangling(s.music, "Ann/Fog/cover.jpg")
			musicRead(s)
		}, at: "/wartung", says: `<a href="/album/Ann/Fog">Ann/Fog</a>`, listed: true, unread: true},
		{name: "music still reading", do: func(s sides) {
			musicRead(s)
			s.stall(s.music, "Ann/Fog", func() { s.read(nil) }, func() bool { return s.lib.Progress().Total > 0 })
		}, at: "/wartung", says: "Die Musik ist noch nicht ganz eingelesen."},

		{name: "books never read", do: func(s sides) { s.read(nil) }, at: carePage, says: "noch nicht alle Ordner"},
		{name: "books failed", do: func(s sides) { musicRead(s); s.readBooks(errGone) }, at: carePage, says: "Einlesen gescheitert: gone"},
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
		}, at: carePage, says: "Noch nicht ganz gelesene Bücher: 1."},
		{name: "books still reading", do: func(s sides) {
			musicRead(s)
			s.stall(s.shelf, "Ann/Fog", func() { s.readBooks(nil) }, func() bool {
				p, err := s.novels.Progress("Novels")
				return err == nil && p.Total > 0
			})
		}, at: carePage, says: "noch nicht alle Ordner"},
	}
}

// newSides serves the pages over two empty libraries that nothing has read.
func newSides(t *testing.T) (sides, *httptest.Server) {
	t.Helper()
	d := testkit.Database(t)
	s := sides{t: t, music: testkit.Folders(t), shelf: testkit.Folders(t), albums: repos.NewAlbums(d), spines: repos.NewBooks(d, "Novels")}
	s.novels = books.New([]books.Library{{Name: "Novels", Folders: s.shelf, Books: s.spines, Marks: repos.NewMark(d).Of("Novels"), Paths: bookRules()}})
	bookServices[d] = s.novels
	s.lib = library.New(s.albums, repos.NewMark(d), s.music, rules(t))
	server, _ := serveInbox(t, d, s.lib, s.music, nil)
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
