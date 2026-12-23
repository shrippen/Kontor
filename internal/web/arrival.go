package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
)

const (
	// arrivalPath leads to a book of the inbox: ?folder=auto/Audiobooks/Fog.
	arrivalPath = "/eingang/hoerbuch"
	// arrivalLimit holds a long description.
	arrivalLimit = 1 << 20
	// peopleSep parts the names in a field; a name may hold a comma.
	peopleSep = "; "
)

func (s *server) arrivalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+arrivalPath, s.arrivalPage)
	s.bookDataRoutes(mux)
	mux.HandleFunc("GET "+arrivalPath+"/cover", s.arrivalCover)
	mux.HandleFunc("GET "+arrivalPath+"/stand", s.arrivalState)
	mux.HandleFunc("POST "+arrivalPath+"/vorschau", s.previewBook)
	mux.HandleFunc("POST "+arrivalPath+"/einlagern", s.storeBook)
	mux.HandleFunc("POST "+arrivalPath+"/abbrechen", s.stopBook)
}

// arrivalAt is a page about a book of the inbox, what "" for its own.
func arrivalAt(what, folder string) string {
	return arrivalPath + what + "?" + url.Values{folderField: {folder}}.Encode()
}

// arrivalData is the page of a book of the inbox. The embedded Arrival has
// the book as its files say it; Fields as it shall be taken in.
type arrivalData struct {
	books.Arrival
	Fields    bookFields
	Parts     []model.BookFile // its audio files, in the order they are heard
	Others    []model.BookFile
	Apart     bool // the parts lie in several folders that are no discs
	State     books.Progress
	Steps     []change.StepView
	Originals int
	WhyNot    string // why Audible was not asked, a key of unasked, or ""
}

// bookFields are the fields of the form.
type bookFields struct {
	Title, Authors, Narrators, Series, Part, Year, ASIN, Language, Description string
}

func fieldsOf(b model.Book) bookFields {
	out := bookFields{Title: b.Title, Authors: strings.Join(b.Authors, peopleSep), Narrators: strings.Join(b.Narrators, peopleSep),
		Year: b.Date, ASIN: b.ASIN, Language: b.Language, Description: b.Description}
	if len(b.Series) > 0 {
		out.Series, out.Part = b.Series[0].Name, b.Series[0].Part
	}
	return out
}

// bookOf puts what the form says into a book; what it has no field for stays.
func bookOf(b model.Book, form url.Values) model.Book {
	value := func(name string) string { return strings.Join(strings.Fields(form.Get(name)), " ") }
	b.Title, b.Date, b.ASIN, b.Language = value("titel"), value("jahr"), strings.ToUpper(value("asin")), value("sprache")
	b.Authors, b.Narrators = books.People(value("autoren")), books.People(value("sprecher"))
	b.Description = strings.TrimSpace(strings.ReplaceAll(form.Get("beschreibung"), "\r\n", "\n"))
	b.Series = nil
	if series := (model.BookSeries{Name: value("reihe"), Part: value("teil")}); series != (model.BookSeries{}) {
		b.Series = []model.BookSeries{series}
	}
	return b
}

func (s *server) arrivalPage(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderField)
	found, err := s.books.Arrival(folder)
	if err != nil {
		s.fail(w, err)
		return
	}
	data := arrivalData{Arrival: found, Fields: fieldsOf(found.Wanted()), Parts: found.Files[:found.Audio], Others: found.Files[found.Audio:]}
	data.Apart = apart(data.Parts)
	if why := r.URL.Query().Get(whyField); unasked[why] != nil {
		data.WhyNot = why
	}
	if data.State, err = s.books.Joining(folder); err != nil {
		s.fail(w, err)
		return
	}
	if found.Change != nil {
		data.Steps, data.Originals = change.Originals(change.View(*found.Change))
	}
	s.render(w, r, "hoerbuch", "arrival.title", data)
}

// apart says whether the parts of a book lie in folders that do not look like
// its discs: they may be two books.
func apart(parts []model.BookFile) bool {
	folders := map[string]bool{}
	discs := true
	for _, part := range parts {
		folder := path.Dir(part.Name)
		folders[folder] = true
		discs = discs && (folder == top || books.IsDisc(path.Base(folder)))
	}
	return len(folders) > 1 && !discs
}

func (s *server) arrivalCover(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderField)
	if address := r.URL.Query().Get(addressField); address != "" {
		thumb, err := s.books.OfferedCover(folder, address)
		s.picture(w, r, thumb, err)
		return
	}
	found, err := s.books.Arrival(folder)
	s.picture(w, r, found.Thumb, err)
}

// arrivalState answers as /stand does, how far the preview is in percent.
func (s *server) arrivalState(w http.ResponseWriter, r *http.Request) {
	now, err := s.books.Joining(r.URL.Query().Get(folderField))
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(scanState{Running: now.Running, Read: now.Read, Total: now.Total, Err: now.Err})
}

// previewBook keeps what the owner entered and queues the preview.
func (s *server) previewBook(w http.ResponseWriter, r *http.Request) {
	if folder, draft, ok := s.bookForm(w, r); ok {
		s.toArrival(w, r, folder, s.books.AskPreview(folder, draft))
	}
}

// storeBook queues the import of the preview the page showed. The inbox says
// what becomes of it: the page is gone with the book.
func (s *server) storeBook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	id, err := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.books.AskStore(r.PostFormValue(folderField), id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}

func (s *server) stopBook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.books.StopPreview(folder)
	s.toArrival(w, r, folder, nil)
}

func (s *server) toArrival(w http.ResponseWriter, r *http.Request, folder string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, arrivalAt("", folder), http.StatusSeeOther)
}
