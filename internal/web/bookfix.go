package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

const (
	// fixLimit holds some thousand picked books.
	fixLimit = 4 << 20
	// pickField is a picked book, "<what the page showed>:<folder>".
	pickField = "buch"
	// tickField says which books are ticked at first: all, but for "keine".
	tickField = "haken"
	tickNone  = "keine"
	// againField differs from that of the page in its links to tick all or none:
	// one to the very address of the page would only scroll.
	againField = "neu"
	againOn    = "1"

	// textShown is how many letters of a text the list shows, of which
	// textBefore go before the first one that other programs show wrong.
	textShown  = 240
	textBefore = 60
)

// fixData is what the maintenance page has of putting right many books at once.
type fixData struct {
	Fix     bookcare.Fixing
	Texts   []textRow            // to pick from; none while nothing can be changed
	Folders []bookcare.FolderFix // the same for the books to move
	Left    []bookcare.FixSkip
	Late    []bookcare.FixSkip // see bookcare.Fixing.Late
	Picks   cut                // of Texts or Folders, which hold what the page shows
	Waits   cut                // of Late and Left, which hold all
	waits   []waiter           // what of them the page shows
	Reload  string             // the query of this page, for after the look
	SendTo  string             // where the book asked for waits, or ""
	Looks   bool               // Kontor still looks around the books
	Blind   string             // why it could not, or ""
	Can     bool               // changes are allowed at all
	None    bool               // no book is ticked, as the owner asked
	Again   string             // againField for the links
	Back    backData
	Refused string // why the last request was, a key of fixRefused, or ""
}

type textRow struct {
	bookcare.TextFix
	Was, Will string // some of the text, as other programs show it and as it will be
	Odd       int    // letters of the whole text that others show wrong
}

// fixRefused are the reasons a request is refused for that the page explains.
var fixRefused = map[string]error{"laeuft": books.ErrNotNow, "keins": bookcare.ErrNonePicked, "aus": books.ErrReadOnly, "voll": jobs.ErrFull, "zurueck": bookcare.ErrNoneBack}

// fixOf is what the page of a library shows of it, with kind listed.
func (s *server) fixOf(r *http.Request, read bookcare.Reading, library string, kind model.HintKind) (data fixData, err error) {
	if why := r.URL.Query().Get(whyField); fixRefused[why] != nil {
		data.Refused = why
	}
	if data.Fix, err = s.care.Fixing(library); err != nil {
		return data, err
	}
	if data.Back, err = s.backOf(library, data.Fix.Run); err != nil {
		return data, err
	}
	data.None = r.URL.Query().Get(tickField) == tickNone
	if r.URL.Query().Get(againField) != againOn {
		data.Again = againOn
	}
	var texts []bookcare.TextFix
	switch kind {
	case model.BookHintFolder:
		err = data.folders(read.Folders())
	case model.BookHintDesc:
		var fixes []bookcare.TextFix
		fixes, data.Left, data.Can, err = s.care.Texts(library)
		if data.Can && data.idle() {
			texts = fixes
			data.Late = data.late(kind, picksOf(fixes, func(fix bookcare.TextFix) bookcare.Pick { return fix.Pick }))
		}
	}
	data.Reload = afterLook(kind, r.URL.Query())
	data.cutLists(r.URL.Query(), texts)
	return data, err
}

// Waiting is how many books are left out, each counted once.
func (d fixData) Waiting() int {
	books := map[string]bool{}
	for _, one := range slices.Concat(d.Late, d.Left) {
		books[one.Folder] = true
	}
	return len(books)
}

// idle says whether books can be picked: no run goes on, and the catalogue knows
// what the last one did.
func (d *fixData) idle() bool { return !d.Fix.Running && !d.Fix.Stale }

// folders takes over what can be moved, and what is known so far of the others.
func (d *fixData) folders(list bookcare.FolderList, err error) error {
	d.Left, d.Can = list.Left, list.Can
	if err != nil || !d.idle() {
		return err
	}
	d.Looks = list.Looks
	if list.Failed != nil {
		d.Blind = list.Failed.Error()
	}
	if d.Can {
		d.Folders = list.Fixes
		d.Late = d.late(model.BookHintFolder, picksOf(list.Fixes, func(fix bookcare.FolderFix) bookcare.Pick { return fix.Pick }))
	}
	return nil
}

// late are the books of the list that the last run left out, if it was for kind.
func (d *fixData) late(kind model.HintKind, offered []bookcare.Pick) []bookcare.FixSkip {
	if d.Fix.Kind != kind {
		return nil
	}
	return d.Fix.Late(offered)
}

func picksOf[T any](fixes []T, pick func(T) bookcare.Pick) (out []bookcare.Pick) {
	for _, fix := range fixes {
		out = append(out, pick(fix))
	}
	return out
}

func textRows(fixes []bookcare.TextFix) (rows []textRow) {
	for _, fix := range fixes {
		before, cut, after := excerpt(fix.Text)
		rows = append(rows, textRow{TextFix: fix, Was: before + garbled(cut) + after, Will: before + cut + after, Odd: odd(fix.Text)})
	}
	return rows
}

// excerpt cuts a text to what shows best whether its letters are right: from
// shortly before the first special one, "… für Müller". before and after are the
// dots for what is missing, or "".
func excerpt(text string) (before, cut, after string) {
	first := strings.IndexFunc(text, func(r rune) bool { return r >= utf8.RuneSelf })
	letters := []rune(text)
	start := max(0, utf8.RuneCountInString(text[:max(first, 0)])-textBefore)
	if start+textShown > len(letters) {
		start = max(0, len(letters)-textShown)
	}
	end := min(start+textShown, len(letters))

	if start > 0 {
		before = "…"
	}
	if end < len(letters) {
		after = "…"
	}
	return before, string(letters[start:end]), after
}

// odd counts the letters that are not the same in every encoding.
func odd(text string) (count int) {
	for _, r := range text {
		if r >= utf8.RuneSelf {
			count++
		}
	}
	return count
}

// garbled is a text as a program shows it that takes it for UTF-8.
func garbled(text string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf {
			return r
		}
		return utf8.RuneError
	}, text)
}

// askFixes queues putting right the picked books that have a finding. The page
// says how far it is.
func (s *server) askFixes(kind model.HintKind, ask func(library string, picks []bookcare.Pick) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !readForm(w, r, fixLimit) {
			return
		}
		var picks []bookcare.Pick
		for _, value := range r.PostForm[pickField] {
			seen, folder, _ := strings.Cut(value, ":")
			picks = append(picks, bookcare.Pick{Folder: folder, Seen: seen})
		}

		library, page := r.PathValue("library"), pageAsked(r.URL.Query())
		if len(picks) > 0 && r.PostFormValue("confirm") != confirmed {
			ask, err := s.askPicked(library, kind, picks, page)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			ask.Action, ask.Fields = r.URL.EscapedPath()+onPage("?", page), fieldsOf(pickField, r.PostForm[pickField])
			s.render(w, r, "buchfrage", "nav.upkeep", ask)
			return
		}
		query := url.Values{"art": {string(kind)}}
		err := ask(library, picks)
		if errors.Is(err, bookcare.ErrNonePicked) {
			query.Set(tickField, tickNone) // as the owner left them
		}
		if err != nil && page > 0 {
			query.Set(pageField, strconv.Itoa(page))
		}
		s.toCare(w, r, library, query, err)
	}
}

// askPicked is the question before a run begins. The buttons of the list have
// confirm; Return on a tick has not, and must not change all at once.
func (s *server) askPicked(library string, kind model.HintKind, picks []bookcare.Pick, page int) (question, error) {
	ask := question{Title: many("care.ask."+string(kind), len(picks)), Text: libraryName(library),
		Leave: carePath(library) + "?art=" + string(kind) + "&" + tickField + "=" + tickNone + onPage("&", page) + listAnchor, Yes: "care.yes." + string(kind), Safe: "confirm.undo"}
	known := map[string]named{}
	if kind == model.BookHintFolder {
		ask.Warn = []said{say{Key: "care.folder.slow"}, say{Key: "care.folder.access"}}
		list, err := s.care.Folders(library)
		if err != nil {
			return ask, err
		}
		for _, fix := range list.Fixes {
			known[fix.Folder] = named{Name: fix.Title, To: libraryPlace(fix.Want)}
		}
	}

	folders := make([]string, len(picks))
	for i, pick := range picks {
		folders[i] = pick.Folder
	}
	faces, err := s.books.Faces(library, folders)
	for _, folder := range folders {
		one := known[folder]
		one.Name, one.Link, one.From = cmp.Or(one.Name, faces[folder].Title, folder), bookPath(library, folder), libraryPlace(folder)
		ask.Names = append(ask.Names, one)
	}
	return ask, err
}

// libraryName names a library of audiobooks: "Bibliothek: Romane".
func libraryName(library string) say { return say{Key: "history.library", Args: []any{library}} }

// toCare leads to the maintenance page once a run is asked for, or was refused
// with err.
func (s *server) toCare(w http.ResponseWriter, r *http.Request, library string, query url.Values, err error) {
	if query == nil {
		query = url.Values{}
	}
	s.leadBack(w, r, carePath(library), query, refusals{whyField, fixRefused}, err)
}

// refusals are the reasons a page explains, and the field of its query that
// names one.
type refusals struct {
	field string
	known map[string]error
}

// leadBack leads to a page once something is asked for, or was refused with err
// for a reason the page explains. Any other error fails.
func (s *server) leadBack(w http.ResponseWriter, r *http.Request, page string, query url.Values, why refusals, err error) {
	for name, known := range why.known {
		if errors.Is(err, known) {
			query.Set(why.field, name)
		}
	}
	if err != nil && !query.Has(why.field) {
		s.fail(w, r, err)
		return
	}
	if len(query) > 0 {
		page += "?" + query.Encode()
	}
	http.Redirect(w, r, page, http.StatusSeeOther)
}

func (s *server) stopFix(w http.ResponseWriter, r *http.Request) {
	library := r.PathValue("library")
	s.care.StopFix(library)
	http.Redirect(w, r, carePath(library), http.StatusSeeOther)
}

// look has Kontor look around the books again, once the owner has tidied up.
func (s *server) look(w http.ResponseWriter, r *http.Request) {
	library := r.PathValue("library")
	query := url.Values{"art": {string(model.BookHintFolder)}}
	if err := s.care.Look(library); errors.Is(err, jobs.ErrFull) {
		query.Set(whyField, "voll")
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, carePath(library)+"?"+query.Encode()+"#liste", http.StatusSeeOther)
}

// lookState answers as /stand does, whether the look goes on.
func (s *server) lookState(w http.ResponseWriter, r *http.Request) {
	running, err := s.care.Looking(r.PathValue("library"))
	state := scanState{Running: running}
	if err != nil {
		state.Err = told(i18n.Pick(r.Header.Get("Accept-Language")), err)
	}
	answerState(w, state)
}

// fixState answers as /stand does, how far the run is.
func (s *server) fixState(w http.ResponseWriter, r *http.Request) {
	now, err := s.care.Fixing(r.PathValue("library"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	answerState(w, scanState{Running: now.Running, Read: now.Seen(), Total: now.Total, Err: noteSaid(now.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))})
}

func answerState(w http.ResponseWriter, state scanState) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(state)
}
