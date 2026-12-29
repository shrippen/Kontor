package web

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
)

const (
	// arrivalPath leads to a book of the inbox: ?folder=auto/Audiobooks/Fog.
	arrivalPath = "/eingang/hoerbuch"
	// arrivalLimit holds a long description.
	arrivalLimit = 1 << 20
	// editedWhy is the value of whyField after fields changed under a preview.
	editedWhy = "felder"
	// newerField names a field a choice left as it was.
	newerField = "neuer"
	// goneKey says on the inbox page that the book asked about left it; the
	// texts are arrival.gone.<value>.
	goneKey    = "buch"
	goneAway   = "weg"
	goneTyped  = "weg-eingaben" // with fields changed, which are lost
	goneStored = "eingelagert"  // the same, but the book was taken in
)

func (s *server) arrivalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+arrivalPath, s.arrivalPage)
	s.bookDataRoutes(mux)
	mux.HandleFunc("GET "+arrivalPath+"/cover", s.arrivalCover)
	mux.HandleFunc("GET "+arrivalPath+"/stand", s.arrivalState)
	mux.HandleFunc("POST "+arrivalPath+"/vorschau", s.previewBook)
	mux.HandleFunc("POST "+arrivalPath+"/einlagern", s.storeBook)
	mux.HandleFunc("POST "+arrivalPath+"/abbrechen", s.stopBook)
	mux.HandleFunc("POST "+arrivalPath+"/verschieben", s.moveBook)
}

// arrivalAt is a page about a book of the inbox, what "" for its own.
func arrivalAt(what, folder string) string {
	return arrivalPath + what + "?" + url.Values{folderField: {folder}}.Encode()
}

// arrivalData is the page of a book of the inbox. The embedded Arrival has
// the book as its files say it; Fields as it shall be taken in.
type arrivalData struct {
	books.Arrival
	Fields    map[string]string // the texts of the fields, by books.BookField
	Shown     map[string]string // what the fields showed, for the next request
	Newer     []string          // fields another window changed, which a choice left alone
	Parts     []model.BookFile  // its audio files, in the order they are heard
	Others    []model.BookFile
	Apart     bool // the parts lie in several folders that are no discs
	State     books.Progress
	Steps     []change.StepView
	Originals int
	Refused   string // why the last request was, a key of notDone or editedWhy, or ""
	WhyNot    string // why nothing was asked, a key of unasked, or ""
}

// seriesWhy is the key of books.ErrSeries in notDone.
const seriesWhy = "series"

// asinShape is what the field takes, see the pattern of the form.
var asinShape = regexp.MustCompile(`^[A-Za-z0-9]{10}$`)

// Odd says whether a folded field holds what is refused: its fold is open
// then, so that it can be seen and pointed to.
func (d arrivalData) Odd() bool {
	asin := d.Fields[string(books.FieldASIN)]
	part, series := d.Fields[string(books.FieldPart)], d.Fields[string(books.FieldSeries)]
	return asin != "" && !asinShape.MatchString(asin) || part != "" && series == "" || d.Refused == seriesWhy
}

func (s *server) arrivalPage(w http.ResponseWriter, r *http.Request) {
	data, err := s.arrivalOf(r.URL.Query().Get(folderField))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	why := r.URL.Query().Get(whyField)
	if unasked[why] != nil {
		data.WhyNot = why
	}
	if why == editedWhy {
		data.Refused = why
	}
	for _, field := range r.URL.Query()[newerField] {
		if slices.Contains(slices.Collect(maps.Values(bookInputs)), books.BookField(field)) {
			data.Newer = append(data.Newer, field)
		}
	}
	s.render(w, r, "hoerbuch", "arrival.title", data)
}

func (s *server) arrivalOf(folder string) (arrivalData, error) {
	found, err := s.books.Arrival(folder)
	if err != nil {
		return arrivalData{}, err
	}
	data := arrivalData{Arrival: found, Fields: map[string]string{}, Shown: shownOf(found.Wanted()), Parts: found.Files[:found.Audio], Others: found.Files[found.Audio:]}
	for field, text := range books.Texts(found.Wanted()) {
		data.Fields[string(field)] = text // a template asks a map for strings only
	}
	data.Apart = books.Apart(data.Parts) && (data.Mix == nil || !data.Mix.Beside)
	if data.State, err = s.books.Joining(folder); err != nil {
		return data, err
	}
	if found.Change != nil {
		data.Steps, data.Originals = change.Originals(change.View(*found.Change))
	}
	return data, nil
}

func (s *server) arrivalCover(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderField)
	if sum := r.URL.Query().Get(pictureField); sum != "" {
		thumb, err := s.books.OfferedCover(folder, sum)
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
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(scanState{Running: now.Running, Read: now.Read, Total: now.Total, Err: noteSaid(now.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))})
}

// previewBook keeps what the owner entered and queues the preview.
func (s *server) previewBook(w http.ResponseWriter, r *http.Request) {
	if folder, edits, ok := s.bookForm(w, r); ok {
		s.toArrival(w, r, folder, s.books.AskPreview(folder, edits))
	}
}

// storeBook queues the import of the preview the page showed. The inbox says
// what becomes of it: the page is gone with the book. Fields changed since are
// not in that preview: they are kept, and nothing is taken in.
func (s *server) storeBook(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, arrivalLimit) {
		return
	}
	folder := r.PostFormValue(folderField)
	// A form without the fields asks for no more than the preview it names.
	if edits, err := editsOf(r.PostForm); err == nil && len(edits) > 0 {
		if err := s.books.Save(folder, edits); err != nil {
			s.refuseBook(w, r, folder, err)
			return
		}
		http.Redirect(w, r, arrivalAt("", folder)+"&"+whyField+"="+editedWhy, http.StatusSeeOther)
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	if err != nil {
		refuse(w, r, http.StatusBadRequest, err)
		return
	}
	if r.PostFormValue("confirm") == confirmed {
		err = s.books.StoreMixed(folder, id, r.PostFormValue("seen"))
	} else {
		err = s.books.AskStore(folder, id)
	}
	if errors.Is(err, books.ErrMixed) {
		s.askMixed(w, r, folder)
		return
	}
	if err != nil {
		s.refuseBook(w, r, folder, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}

// askMixed shows what the files of a book name, and asks whether they are one.
// Asked again after a yes, they name something else by now.
func (s *server) askMixed(w http.ResponseWriter, r *http.Request, folder string) {
	found, err := s.books.Arrival(folder)
	if err != nil || found.Mix == nil || found.Change == nil {
		s.toArrival(w, r, folder, err) // it changed just now
		return
	}
	view, status := confirmView{question: askMix(found), Mix: found.Mix}, http.StatusOK
	if r.PostFormValue("confirm") == confirmed {
		view.Warn, status = []said{say{Key: "confirm.mixed.newer"}}, http.StatusConflict
	}
	s.renderAs(w, r, status, "bestaetigen", "nav.inbox", view)
}

// moveBook asks whether a book shall go to the other lane (A-01), and queues
// the move after the yes.
func (s *server) moveBook(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder, lane := r.PostFormValue(folderField), r.PostFormValue("lane")
	if r.PostFormValue("confirm") != confirmed {
		to, err := s.books.ShowLane(folder, lane)
		if err != nil {
			s.refuseBook(w, r, folder, err)
			return
		}
		s.render(w, r, "bestaetigen", "nav.inbox", confirmView{question: askLane(folder, to)})
		return
	}
	if err := s.books.AskLane(folder, lane); err != nil {
		s.refuseBook(w, r, folder, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}

// stopBook ends the preview, whatever becomes of the fields.
func (s *server) stopBook(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, arrivalLimit) {
		return
	}
	folder := r.PostFormValue(folderField)
	s.books.StopPreview(folder)
	edits, err := editsOf(r.PostForm)
	if err != nil {
		s.toArrival(w, r, folder, nil)
		return
	}
	s.toArrival(w, r, folder, s.books.Save(folder, edits))
}

func (s *server) toArrival(w http.ResponseWriter, r *http.Request, folder string, err error) {
	if err != nil {
		s.refuseBook(w, r, folder, err)
		return
	}
	http.Redirect(w, r, arrivalAt("", folder), http.StatusSeeOther)
}
