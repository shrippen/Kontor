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
	// pictureField names a cover of a service by its sum.
	pictureField = "bild"
	// seenField has books.Arrival.Seen of the page.
	seenField = "gesehen"
	// searchAt names the service to search, offerFrom the one of the offer
	// shown; releaseField a hit of MusicBrainz, hitField one of Audible.
	searchAt     = "bei"
	offerFrom    = "von"
	releaseField = "release"
	hitField     = "treffer"
	// whyField tells the page why nothing was asked at all.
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
	mux.HandleFunc("POST "+arrivalPath+"/speichern", s.saveBook)
	mux.HandleFunc("POST "+arrivalPath+"/holen", s.fetchBook)
	mux.HandleFunc("POST "+arrivalPath+"/uebernehmen", s.takeBook)
	mux.HandleFunc("POST "+arrivalPath+"/eigenes", s.ownBook)
}

// bookForm reads what the owner changed on the page of a book.
func (s *server) bookForm(w http.ResponseWriter, r *http.Request) (folder string, edits books.Edits, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, arrivalLimit)
	err := r.ParseForm()
	if err == nil {
		edits, err = editsOf(r.PostForm)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return "", nil, false
	}
	return r.PostForm.Get(folderField), edits, true
}

func (s *server) saveBook(w http.ResponseWriter, r *http.Request) {
	if folder, edits, ok := s.bookForm(w, r); ok {
		s.toArrival(w, r, folder, s.books.Save(folder, edits))
	}
}

func (s *server) searchBook(w http.ResponseWriter, r *http.Request) {
	folder, edits, ok := s.bookForm(w, r)
	if !ok {
		return
	}
	search := s.books.AskSearch
	if model.BookService(r.PostForm.Get(searchAt)) == model.FromMusicBrainz {
		search = s.books.AskReleaseSearch
	}
	s.toData(w, r, folder, search(folder, edits))
}

// fetchBook asks about the hit that was chosen, else about the ASIN entered.
func (s *server) fetchBook(w http.ResponseWriter, r *http.Request) {
	folder, edits, ok := s.bookForm(w, r)
	if !ok {
		return
	}
	if release := r.PostForm.Get(releaseField); release != "" {
		s.toData(w, r, folder, s.books.AskRelease(folder, edits, release))
		return
	}
	s.toData(w, r, folder, s.books.AskBook(folder, edits, r.PostForm.Get(hitField)))
}

func (s *server) takeBook(w http.ResponseWriter, r *http.Request) {
	folder, edits, ok := s.bookForm(w, r)
	if !ok {
		return
	}
	picks := books.Picks{ID: r.PostForm.Get("angebot"), Service: model.BookService(r.PostForm.Get(offerFrom)), Seen: r.PostForm.Get(seenField), From: map[books.BookField]books.Source{}, Newer: newerThan(r.PostForm)}
	for name := range r.PostForm {
		if field, ok := strings.CutPrefix(name, takeField); ok {
			picks.From[books.BookField(field)] = books.Source(r.PostForm.Get(name))
		}
	}
	newer, err := s.books.Take(folder, edits, picks)
	if err != nil || len(newer) == 0 {
		s.toArrival(w, r, folder, err)
		return
	}
	query := url.Values{folderField: {folder}}
	for _, field := range newer {
		query.Add(newerField, string(field))
	}
	http.Redirect(w, r, arrivalPath+"?"+query.Encode(), http.StatusSeeOther)
}

// ownBook gives the cover or the chapters of the files back.
func (s *server) ownBook(w http.ResponseWriter, r *http.Request) {
	if folder, edits, ok := s.bookForm(w, r); ok {
		s.toArrival(w, r, folder, s.books.TakeOwn(folder, edits, r.PostForm.Get(seenField), books.BookField(r.PostForm.Get("was"))))
	}
}

// offeredCover is the address of Kontor's copy of a cover of a service.
func offeredCover(folder, sum string) string {
	return arrivalPath + "/cover?" + url.Values{folderField: {folder}, pictureField: {sum}}.Encode()
}

// toData leads back to what the service says, or to why it was not asked.
func (s *server) toData(w http.ResponseWriter, r *http.Request, folder string, err error) {
	query := url.Values{folderField: {folder}}
	for why, known := range unasked {
		if errors.Is(err, known) {
			query.Set(whyField, why)
			err = nil
		}
	}
	if err != nil {
		s.refuseBook(w, r, folder, err)
		return
	}
	http.Redirect(w, r, arrivalPath+"?"+query.Encode()+"#audible", http.StatusSeeOther)
}

// lengthOff says how far a length of a service is from that of the files, or ""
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
