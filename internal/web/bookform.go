package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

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
	"titel": books.FieldTitle, "autoren": books.FieldAuthors, "sprecher": books.FieldNarrators, "reihe": books.FieldSeries,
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

// Shown is what the page says it showed, by the names of its inputs.
func (f bookFields) Shown() map[string]string {
	return map[string]string{
		"titel": shown(f.Title), "autoren": shown(f.Authors), "sprecher": shown(f.Narrators), "reihe": shown(f.Series), "teil": shown(f.Part),
		"jahr": shown(f.Year), "asin": shown(f.ASIN), "sprache": shown(f.Language), "beschreibung": shown(f.Description),
	}
}

// shown is a short hash of a text, but for what a browser changes of itself:
// line ends, and signs it cannot send.
func shown(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:4])
}

// oneLine is how an input shows a text: it has no line breaks.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// notDone are the reasons a request is refused for that the page explains.
var notDone = map[string]error{
	"draft": books.ErrDraft, "notnow": books.ErrNotNow, "noplan": books.ErrNoPlan, "offer": books.ErrOffer, "seen": books.ErrSeen, "full": jobs.ErrFull,
}

// refuseBook shows the page once more, with the reason: what was typed is in
// its fields again.
func (s *server) refuseBook(w http.ResponseWriter, r *http.Request, folder string, err error) {
	for why, known := range notDone {
		if !errors.Is(err, known) {
			continue
		}
		data, wrong := s.arrivalOf(folder)
		if wrong != nil {
			s.fail(w, wrong)
			return
		}
		status := http.StatusConflict
		if known == books.ErrDraft {
			status = http.StatusBadRequest
		}
		data.Refused = why
		s.renderAs(w, r, status, "hoerbuch", "arrival.title", data)
		return
	}
	s.fail(w, err)
}
