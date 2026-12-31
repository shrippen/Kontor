package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// shownField, with the name of a field, says what the page showed there: only
// what differs from that was typed by the owner.
//
//	jahr=2020 & war.jahr=e3b0c442 (of "") ─► the year was changed
const shownField = "war."

// bookInputs are the inputs of the form and what they are to the service.
var bookInputs = map[string]books.BookField{
	"titel": books.FieldTitle, "untertitel": books.FieldSubtitle, "verlag": books.FieldPublisher, "autoren": books.FieldAuthors, "sprecher": books.FieldNarrators, "reihe": books.FieldSeries,
	"teil": books.FieldPart, "jahr": books.FieldYear, "asin": books.FieldASIN, "sprache": books.FieldLanguage, "beschreibung": books.FieldAbout,
}

var errForm = errors.New("the form lacks a field, or what the page showed there: load the page again")

// editsOf are the fields changed on the page. One that lacks is an error: to
// guess would undo what was entered in another window.
func editsOf(form url.Values) (books.Edits, error) {
	edits := books.Edits{}
	for input, field := range bookInputs {
		if !form.Has(input) || !form.Has(shownField+input) {
			return nil, errForm
		}
		if value := form.Get(input); shown(value) != form.Get(shownField+input) {
			edits[field] = value
		}
	}
	return edits, nil
}

// shownOf is what the page says it showed of a book, by the names of its inputs.
func shownOf(b model.Book) map[string]string {
	texts, out := books.Texts(b), map[string]string{}
	for input, field := range bookInputs {
		out[input] = shown(texts[field])
	}
	return out
}

// newerThan says whether a field as stored is not what the page showed.
func newerThan(form url.Values) func(books.BookField, string) bool {
	return func(field books.BookField, stored string) bool {
		for input, name := range bookInputs {
			if name == field {
				return shown(stored) != form.Get(shownField+input)
			}
		}
		return false
	}
}

// shown is a short hash of a text, whatever line ends a browser makes of it.
func shown(text string) string {
	sum := sha256.Sum256([]byte(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)))
	return hex.EncodeToString(sum[:4])
}

// notDone are the reasons a request is refused for that the page explains; the
// first that fits counts.
var notDone = []struct {
	why   string
	known error
}{
	{"series", books.ErrSeries}, {"part", books.ErrPartList}, {"draft", books.ErrDraft}, {"late", books.ErrLate}, {"notnow", books.ErrNotNow}, {"nopreview", books.ErrNoPreview}, {"noplan", books.ErrNoPlan},
	{"settled", books.ErrSettled}, {"offer", books.ErrOffer}, {"seen", books.ErrSeen}, {"full", jobs.ErrFull},
}

// bookGone leads to the inbox, away from the page of a book that is no longer
// there. Taken in with the change the page names, and no field changed since,
// the button was pressed twice. Else the inbox says that its folder was moved,
// renamed or deleted, and that what was typed is not kept.
func (s *server) bookGone(w http.ResponseWriter, r *http.Request) {
	edits, _ := editsOf(r.PostForm) // none in a form without the fields
	why := goneAway
	if len(edits) > 0 {
		why = goneTyped
	}
	id, err := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	if err == nil {
		if entry, err := s.History.Entry(id); err == nil && entry.State == model.StateApplied {
			why = goneStored
		}
	}
	if why == goneStored && len(edits) == 0 {
		http.Redirect(w, r, inboxPath, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, inboxPath+"?"+goneKey+"="+why, http.StatusSeeOther)
}

// refuseBook shows the page once more, with the reason. What was typed is
// saved and in its fields again, except for ErrLate, which says so.
func (s *server) refuseBook(w http.ResponseWriter, r *http.Request, folder string, err error) {
	if errors.Is(err, books.ErrNoBook) {
		s.bookGone(w, r)
		return
	}
	for _, reason := range notDone {
		if !errors.Is(err, reason.known) {
			continue
		}
		data, wrong := s.arrivalOf(folder)
		if wrong != nil {
			s.fail(w, r, wrong)
			return
		}
		status := http.StatusConflict
		if errors.Is(err, books.ErrDraft) || errors.Is(err, books.ErrPartList) {
			status = http.StatusBadRequest
		}
		data.Refused = reason.why
		s.renderAs(w, r, status, "hoerbuch", "arrival.title", data)
		return
	}
	s.fail(w, r, err)
}
