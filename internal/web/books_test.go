package web_test

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/services/originals"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// bookFolders holds the libraries of audiobooks of a test by their database;
// it adds them before it serves the pages.
var bookFolders = map[*sql.DB]map[string]files.Folders{}

// cares hold the one Care of each service a test has pages or runs for.
var cares = map[*books.Service]*bookcare.Care{}

// originalServices hold the originals of each service of books.
var originalServices = map[*books.Service]*originals.Service{}

func originalsOf(t testing.TB, service *books.Service) *originals.Service {
	if originalServices[service] == nil {
		keep(t, originalServices, service, originals.New(service))
	}
	return originalServices[service]
}

func careOf(t testing.TB, service *books.Service) *bookcare.Care {
	if cares[service] == nil {
		keep(t, cares, service, bookcare.New(service, originalsOf(t, service)))
	}
	return cares[service]
}

// shelves reads the libraries of audiobooks of a test. One without files is
// not read and keeps the books the test stored.
func shelves(d *sql.DB) *books.Service {
	if ready := bookServices[d]; ready != nil {
		return ready
	}
	var libraries []books.Library
	for _, name := range slices.Sorted(maps.Keys(bookFolders[d])) {
		libraries = append(libraries, books.Library{Name: name, Folders: bookFolders[d][name], Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name), Paths: bookRules()})
	}
	service := books.New(libraries)
	service.UseChapters(twoChapters{})
	for _, name := range service.Names() {
		service.Scan(context.Background(), name, func(look func() error) error { return look() })
	}
	return service
}

func bookRules() *paths.Rules {
	out, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title/$title"}}})
	if err != nil {
		panic(err)
	}
	return out
}

type twoChapters struct{}

func (twoChapters) Chapters(context.Context, string) ([]model.Chapter, error) {
	return []model.Chapter{{Title: "The <Fog>"}, {Start: 65 * time.Second, Title: "The Sea"}}, nil
}

func TestBookPages(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	const name = "Novels & Plays"
	keep(t, bookFolders, d, map[string]files.Folders{name: folders})
	lib := folders[model.RootLibrary]
	fog := filepath.Join(lib, "Ann/#1 Fog?/b.m4b")
	testkit.Audio(t, fog, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann; Cy"}, "COMPOSER": {"Bob"}, "SERIES": {"Water"}, "SERIES-PART": {"2"}, "ASIN": {"B01"}, "DATE": {"2020"}, "PODCASTDESC": {"Wet.\n\nVery."}})
	testkit.Pictures(t, fog, 1)
	testkit.Audio(t, filepath.Join(lib, "loose.mp3"), model.Tags{"ALBUM": {"Loose"}})
	if err := os.Mkdir(filepath.Join(lib, "Broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "Broken/b.m4b"), []byte("no sound"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))

	const shelf, book = "/hoerbuecher/Novels%20&%20Plays", "/hoerbuecher/Novels%20&%20Plays/buch/Ann/%231%20Fog%3F"
	for _, c := range []struct {
		path, lang string
		want       []string
		not        string
	}{
		{"/", "de", []string{`<a href="` + strings.ReplaceAll(shelf, "&", "&amp;") + `"><span>Hörbücher</span></a>`}, ""},
		{shelf, "de", []string{"3 Bücher", "Fog", "Ann, Cy · Water 2", "Loose", `aria-current="page"><span>Hörbücher`, "data-item", `type="search"`}, ""},
		{shelf + "?q=bob&sortierung=title", "en", []string{"1 books", "Fog", `value="title" selected`}, "Loose"},
		{shelf + "?q=nobody", "de", []string{"Kein Buch passt"}, "Fog"},
		{shelf + "?seite=100000000000000000", "de", []string{"3 Bücher"}, ""},
		{book, "de", []string{"Water, Teil 2", "Gelesen von Bob", "ASIN B01", "2020", "<p>Wet.</p><p>Very.</p>", "The &lt;Fog&gt;", "The Sea", "1:05", "b.m4b"}, "Titel</th>"},
		{shelf + "/buch/Broken", "de", []string{"Nicht lesbar: 1", "Das nächste Einlesen versucht es wieder"}, "hat keine Kapitel"},
		{shelf + "/buch/", "de", []string{"Loose", "loose.mp3"}, ""},
		{"/stand?bibliothek=Novels+%26+Plays", "de", []string{`"running":false`, `"total":3`}, ""},
	} {
		code, body := get(t, server, c.path, c.lang)
		if code != http.StatusOK {
			t.Errorf("%s: %d", c.path, code)
		}
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q in\n%s", c.path, want, body)
			}
		}
		if c.not != "" && strings.Contains(body, c.not) {
			t.Errorf("%s: %q", c.path, c.not)
		}
	}
	for path, want := range map[string]int{
		shelf + "/cover/Ann/%231%20Fog%3F": http.StatusOK,
		shelf + "/cover/":                  http.StatusNotFound,
		shelf + "/buch/Ann":                http.StatusNotFound,
		"/hoerbuecher/other":               http.StatusNotFound,
		"/hoerbuecher/other/buch/Ann":      http.StatusNotFound,
		"/stand?bibliothek=other":          http.StatusNotFound,
	} {
		if code, _ := get(t, server, path, ""); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
}

// Without libraries of audiobooks no page names any.
func TestNoBooks(t *testing.T) {
	server := site(t)
	for _, path := range []string{"/", "/bibliothek"} {
		if _, body := get(t, server, path, "de"); strings.Contains(body, "/hoerbuecher") {
			t.Errorf("%s leads to audiobooks", path)
		}
	}
}

// speedBooks is more than the owner's larger library of audiobooks has (788).
const speedBooks = 1000

// A shelf at full size and a book of many chapters answer within the budget.
func TestSpeedBooks(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	store := repos.NewBooks(d, "novels")
	for i := range speedBooks {
		book := model.BookEntry{Folder: fmt.Sprintf("Author %d/Book %d", i%200, i), Format: "m4b", Audio: 1, Color: "#336699", Thumb: []byte{1},
			Book: model.Book{Title: fmt.Sprintf("Book %d", i), Authors: []string{fmt.Sprintf("Author %d", i%200)}, Narrators: []string{"Bob"},
				Series: []model.BookSeries{{Name: fmt.Sprintf("Series %d", i%300), Part: fmt.Sprint(i % 9)}}, Description: strings.Repeat("Wet. ", 400), Length: 9 * time.Hour}}
		for n := range 60 {
			book.Chapters = append(book.Chapters, model.Chapter{Start: time.Duration(n) * time.Minute, Title: fmt.Sprintf("Chapter %d", n)})
		}
		if err := store.Put(book); err != nil {
			t.Fatal(err)
		}
	}

	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	for _, path := range []string{"/hoerbuecher/novels", "/hoerbuecher/novels?sortierung=series&q=book", "/hoerbuecher/novels?ansicht=reihe", "/hoerbuecher/novels/wartung", "/hoerbuecher/novels/wartung?art=book.asin", "/hoerbuecher/novels/buch/Author%207/Book%207"} {
		timed(t, server, path)
	}
	if err := store.SetShut(speedShut("Author")); err != nil {
		t.Fatal(err)
	}
	timed(t, server, "/hoerbuecher/novels/wartung")
	timed(t, server, "/hoerbuecher/novels/wartung?art=book.folder")
}
