package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/services/volumes"
)

// booksPath leads to the libraries of audiobooks, each below its name.
const booksPath = "/hoerbuecher"

func (s *server) bookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+booksPath+"/{library}", s.booksPage)
	mux.HandleFunc("GET "+booksPath+"/{library}/buch/{folder...}", s.bookPage)
	mux.HandleFunc("GET "+booksPath+"/{library}/bearbeiten/{folder...}", s.bookEditPage)
	mux.HandleFunc("POST "+booksPath+"/{library}/bearbeiten/{folder...}", s.askBookEdit)
	mux.HandleFunc("POST "+booksPath+"/{library}/schreiben/{folder...}", s.writeBookEdit)
	mux.HandleFunc("GET "+booksPath+"/{library}/vorschau/{id}", s.bookEditCover)
	mux.HandleFunc("GET "+booksPath+"/{library}/wartung", s.carePage)
	mux.HandleFunc("GET "+booksPath+"/{library}/wartung/stand", s.fixState)
	mux.HandleFunc("POST "+booksPath+"/{library}/wartung/texte", s.askFixes(model.BookHintDesc, s.care.AskTexts))
	mux.HandleFunc("POST "+booksPath+"/{library}/wartung/verschieben", s.askFixes(model.BookHintFolder, s.care.AskFolders))
	mux.HandleFunc("POST "+booksPath+"/{library}/wartung/stopp", s.stopFix)
	mux.HandleFunc("POST "+booksPath+"/{library}/wartung/zuruecknehmen", s.undoRun)
	mux.HandleFunc("GET "+booksPath+"/{library}/wartung/nachsehen", s.lookState)
	mux.HandleFunc("POST "+booksPath+"/{library}/wartung/nachsehen", s.look)
	mux.HandleFunc("GET "+booksPath+"/{library}/cover/{folder...}", s.bookCover)
	mux.HandleFunc("POST "+booksPath+"/{library}/reihen", s.askVolumes)
}

func shelfPath(library string) string { return booksPath + "/" + url.PathEscape(library) }

func bookPath(library, folder string) string {
	return shelfPath(library) + "/buch/" + escapePath(folder)
}

func thumbPath(library, folder string) string {
	return shelfPath(library) + "/cover/" + escapePath(folder)
}

// stateURL is where a page asks how far the scan of what it shows is.
func stateURL(library string) string {
	if library == "" {
		return statePath
	}
	return statePath + "?" + url.Values{stateShelf: {library}}.Encode()
}

// scanText is the key of what a running scan says: of the music or of books.
func scanText(library string) string {
	if library == "" {
		return "scan.of"
	}
	return "books.scan"
}

// bookScan is the scan of a library of audiobooks, as the strip shows it.
func (s *server) bookScan(name string) (library.Progress, error) {
	p, err := s.books.Progress(name)
	return library.Progress{Running: p.Running, Read: p.Read, Total: p.Total, Err: p.Err}, err
}

// showBooks shows a page about a library of audiobooks.
func (s *server) showBooks(w http.ResponseWriter, r *http.Request, page, title string, data any) {
	name := r.PathValue("library")
	state, err := s.bookScan(name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.show(w, r, http.StatusOK, view{Page: page, Title: title, Data: data, Scan: state, Shelf: name})
}

type booksData struct {
	Library    string
	Query      books.Query
	Orders     []books.Order
	All, Found int
	Looks      []look
	Series     string        // bySeries, or ""
	Groups     []books.Group // bySeries, else Books
	Books      []model.BookEntry
	More, Back string // links to the pages beside this one, or ""

	Volumes map[string]volumes.State // of the series of Groups, by name
	Asking  bool                     // some of them are being asked
	Address string                   // the query of this page, to come back
}

// bySeries is the look that puts the volumes of a series together.
const bySeries = "reihe"

func (s *server) booksPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("library")
	all, err := s.books.Cards(name)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	params := r.URL.Query()
	q := books.Query{Text: params.Get("q"), Order: books.Order(params.Get("sortierung"))}
	data := booksData{Library: name, Query: q, Orders: books.Orders, All: len(all), Looks: looks(params, "books.single", "books.byseries", bySeries)}
	if params.Get(lookParam) == bySeries {
		data.Series = bySeries
		pages := books.BySeries(all, q.Text, pageSize)
		var page int
		page, data.Back, data.More = turn(params, pageField, len(pages))
		for _, group := range slices.Concat(pages...) {
			data.Found += len(group.Books)
		}
		if len(pages) > 0 {
			data.Groups = pages[page]
		}
		data.Address = params.Encode()
		if data.Volumes, data.Asking, err = s.volumesOf(name, data.Groups); err != nil {
			s.fail(w, r, err)
			return
		}
		s.showBooks(w, r, "buecher", name, data)
		return
	}
	found := books.Find(all, q)
	data.Found = len(found)
	shown, part := cutList(found, pageSize, pageAddress(params, pageField, ""))
	data.Books, data.Back, data.More = shown, part.Back, part.More
	s.showBooks(w, r, "buecher", name, data)
}

type bookData struct {
	Library  string
	Book     model.BookEntry
	Color    string
	About    []string // the paragraphs of its description
	Chapters []chapterRow
	Folded   bool             // Chapters are many
	Hints    []model.HintKind // what it needs, as on the upkeep page

	Volumes    books.Row // others of its series
	AllVolumes string    // the query that lists them all, if not all are shown; or ""
	State      volumes.State
}

// manyChapters is from how many on the chapters of a book are folded.
const manyChapters = 10

// volumesShown is how many other volumes of its series a book shows.
const volumesShown = 8

// chapterRow is a chapter with its length, which the files do not say.
type chapterRow struct {
	model.Chapter
	Length time.Duration
}

func (s *server) bookPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("library")
	book, err := s.books.Book(name, folderOf(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}

	data := bookData{Library: name, Book: book, Chapters: chapterRows(book)}
	data.Folded = len(data.Chapters) >= manyChapters
	if data.Hints, err = s.care.HintsOf(name, book.Folder); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Volumes, err = s.books.Volumes(name, book, volumesShown); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Volumes.Series != "" {
		known, err := s.volumes.Of(name, []string{data.Volumes.Series}, time.Now())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		data.State = known[data.Volumes.Series]
	}
	if data.Volumes.All > len(data.Volumes.Near) {
		data.AllVolumes = "?" + url.Values{lookParam: {bySeries}, "q": {data.Volumes.Series}}.Encode()
	}
	if book.Color != "" {
		data.Color = shownCover
	}
	for line := range strings.Lines(book.Description) {
		if line = strings.TrimSpace(line); line != "" {
			data.About = append(data.About, line)
		}
	}
	s.showBooks(w, r, "buch", book.Title, data)
}

// chapterRows gives each chapter the time to the next, the last that to the
// end of the book.
func chapterRows(book model.BookEntry) []chapterRow {
	var out []chapterRow
	end := book.Length
	for _, chapter := range slices.Backward(book.Chapters) {
		out = append(out, chapterRow{Chapter: chapter, Length: max(end-chapter.Start, 0)})
		end = chapter.Start
	}
	slices.Reverse(out)
	return out
}

func (s *server) bookCover(w http.ResponseWriter, r *http.Request) {
	thumb, err := s.books.Thumb(r.PathValue("library"), folderOf(r))
	s.picture(w, r, thumb, err)
}
