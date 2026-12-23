package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
)

const (
	// fromAudible is the value of a field to take from there.
	fromAudible = "audible"
	// addressField names a cover of Audible by where it came from.
	addressField = "bild"
	// whyField tells the page why Audible was not asked at all.
	whyField = "grund"

	// A length further off than both is another recording, or a part of one:
	// Audible counts whole minutes and has an intro.
	offLeast = 2 * time.Minute
	offShare = 50 // one part in so many
)

// unasked are the values of whyField.
var unasked = map[string]error{"worte": books.ErrNoWords, "asin": books.ErrASIN}

func (s *server) bookDataRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+arrivalPath+"/suchen", s.searchBook)
	mux.HandleFunc("POST "+arrivalPath+"/holen", s.fetchBook)
	mux.HandleFunc("POST "+arrivalPath+"/uebernehmen", s.takeBook)
	mux.HandleFunc("POST "+arrivalPath+"/eigenes", s.ownBook)
}

// bookForm reads the fields of a book as the page has them, saved or not.
func (s *server) bookForm(w http.ResponseWriter, r *http.Request) (folder string, draft model.Book, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, arrivalLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", draft, false
	}
	folder = r.PostForm.Get(folderField)
	found, err := s.books.Arrival(folder)
	if err != nil {
		s.fail(w, err)
		return "", draft, false
	}
	return folder, bookOf(found.Wanted(), r.PostForm), true
}

func (s *server) searchBook(w http.ResponseWriter, r *http.Request) {
	if folder, draft, ok := s.bookForm(w, r); ok {
		s.toAudible(w, r, folder, s.books.AskSearch(folder, draft))
	}
}

// fetchBook asks about the hit that was chosen, else about the ASIN entered.
func (s *server) fetchBook(w http.ResponseWriter, r *http.Request) {
	if folder, draft, ok := s.bookForm(w, r); ok {
		asin := draft.ASIN
		if hit := r.PostForm.Get("treffer"); hit != "" {
			asin = hit
		}
		s.toAudible(w, r, folder, s.books.AskBook(folder, draft, asin))
	}
}

func (s *server) takeBook(w http.ResponseWriter, r *http.Request) {
	folder, draft, ok := s.bookForm(w, r)
	if !ok {
		return
	}
	var fields []books.BookField
	for name := range r.PostForm {
		if field, ok := strings.CutPrefix(name, takeField); ok && r.PostForm.Get(name) == fromAudible {
			fields = append(fields, books.BookField(field))
		}
	}
	s.toArrival(w, r, folder, s.books.Take(folder, draft, r.PostForm.Get("angebot"), fields))
}

// ownBook gives the cover or the chapters of the files back.
func (s *server) ownBook(w http.ResponseWriter, r *http.Request) {
	if folder, draft, ok := s.bookForm(w, r); ok {
		s.toArrival(w, r, folder, s.books.TakeOwn(folder, draft, books.BookField(r.PostForm.Get("was"))))
	}
}

// offeredCover is an address of Kontor's copy of a cover of Audible.
func offeredCover(folder, address string) string {
	return arrivalPath + "/cover?" + url.Values{folderField: {folder}, addressField: {address}}.Encode()
}

// toAudible leads back to what Audible says, or to why it was not asked.
func (s *server) toAudible(w http.ResponseWriter, r *http.Request, folder string, err error) {
	query := url.Values{folderField: {folder}}
	for why, known := range unasked {
		if errors.Is(err, known) {
			query.Set(whyField, why)
			err = nil
		}
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, arrivalPath+"?"+query.Encode()+"#audible", http.StatusSeeOther)
}

// lengthOff says how far a length of Audible is from that of the files, or ""
// if they may be one recording.
func lengthOff(lang i18n.Lang, theirs, own time.Duration) string {
	off := theirs - own
	if theirs == 0 || own == 0 || off.Abs() <= max(offLeast, own/offShare) {
		return ""
	}
	if off < 0 {
		return i18n.T(lang, "arrival.data.shorter", clock(-off))
	}
	return i18n.T(lang, "arrival.data.longer", clock(off))
}
