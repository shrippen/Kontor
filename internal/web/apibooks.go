package web

import (
	"net/http"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

type apiSeries struct {
	Name string `json:"name"`
	Part string `json:"part"`
}

type apiBook struct {
	Library   string      `json:"library"`
	Folder    string      `json:"folder"`
	Title     string      `json:"title"`
	Subtitle  string      `json:"subtitle"`
	Authors   []string    `json:"authors"`
	Narrators []string    `json:"narrators"`
	Series    []apiSeries `json:"series"`
	Date      string      `json:"date"`
	ASIN      string      `json:"asin"`
	Format    string      `json:"format"`
	Seconds   int         `json:"seconds"`
}

type apiChapter struct {
	Title   string `json:"title"`
	Seconds int    `json:"start_seconds"`
}

type apiBookFull struct {
	apiBook
	Publisher   string       `json:"publisher"`
	Language    string       `json:"language"`
	Genres      []string     `json:"genres"`
	ISBN        string       `json:"isbn"`
	Description string       `json:"description"`
	Files       int          `json:"files"`
	Broken      int          `json:"broken_files"`
	Chapters    []apiChapter `json:"chapters"`
}

func bookOf(library string, b model.BookEntry) apiBook {
	out := apiBook{Library: library, Folder: b.Folder, Title: b.Title, Subtitle: b.Subtitle, Authors: listed(b.Authors),
		Narrators: listed(b.Narrators), Series: []apiSeries{}, Date: b.Date, ASIN: b.ASIN, Format: b.Format, Seconds: seconds(b.Length)}
	for _, one := range b.Series {
		out.Series = append(out.Series, apiSeries(one))
	}
	return out
}

// listed is the list itself, [] rather than null.
func listed(list []string) []string { return append([]string{}, list...) }

// apiBooks lists the audiobooks of ?library=, or of all.
func (s *server) apiBooks(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	names := s.books.Names()
	if params.Has("library") {
		names = []string{params.Get("library")}
	}
	var out []apiBook
	for _, name := range names {
		all, err := s.books.Cards(name)
		if err != nil {
			apiFail(w, err)
			return
		}
		for _, book := range books.Find(all, books.Query{Text: params.Get("q")}) {
			out = append(out, bookOf(name, book))
		}
	}
	apiPage(w, r, out)
}

func (s *server) apiBook(w http.ResponseWriter, r *http.Request) {
	library := r.PathValue("library")
	book, err := s.books.Book(library, r.PathValue("folder"))
	if err != nil {
		apiFail(w, err)
		return
	}
	out := apiBookFull{apiBook: bookOf(library, book), Publisher: book.Publisher, Language: book.Language, Genres: listed(book.Genres),
		ISBN: book.ISBN, Description: book.Description, Files: book.Audio, Broken: book.Broken, Chapters: []apiChapter{}}
	for _, c := range book.Chapters {
		out.Chapters = append(out.Chapters, apiChapter{Title: c.Title, Seconds: seconds(c.Start)})
	}
	apiAnswer(w, http.StatusOK, out)
}
