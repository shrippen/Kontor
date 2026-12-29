package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/originals"
)

// originalsPath is the page of the originals of the audiobooks (G-07).
const originalsPath = "/wartung/originale"

const (
	// checkRun asks /stand for the check alone.
	checkRun = "pruefen"
	// refusedField says why a button did nothing.
	refusedField = "grund"
	// retireRun asks /stand for the run over originals.
	retireRun = "lauf"

	nameField           = "name"
	libraryField        = "bibliothek"
	originalFolderField = "ordner"
	fileSeenField       = "gesehen"
)

// refusedAsked are the reasons a click is answered with, by their texts
// originals.refused.<why>.
var refusedAsked = map[string]error{
	"notready": originals.ErrNotReady,
	"gone":     originals.ErrNoOriginal,
}

func (s *server) originalsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+originalsPath, s.originalsPage)
	mux.HandleFunc("GET "+originalsPath+"/stand", s.originalsState)
	mux.HandleFunc("POST "+originalsPath+"/pruefen", s.checkAll)
	mux.HandleFunc("POST "+originalsPath+"/stopp", s.stopCheck)
	mux.HandleFunc("POST "+originalsPath+"/wegraeumen", s.retire)
	mux.HandleFunc("POST "+originalsPath+"/auswahl", s.retireAll)
	mux.HandleFunc("POST "+originalsPath+"/anhalten", s.stopRetiring)
	mux.HandleFunc("POST "+originalsPath+"/zuruecknehmen", s.retireBack)
}

type originalsData struct {
	originals.Review
	Rows  []originalRow // of Ready, those of this page
	Cut   cut
	Size  int64           // of all of Ready
	Run   bookcare.Fixing // over originals
	Stand []model.Change  // of Run, those still in the trash
	None  bool            // no original is ticked, as the owner asked
	Again string          // againField for the links
	Folds []originalFold
	Care  string // address of the maintenance of the audiobooks
	Why   string // why the last click did nothing
	Total int
}

// Long says whether the list of ready originals is longer than a screen.
func (d originalsData) Long() bool { return len(d.Rows) > pickScreen }

// originalFold is a folded group of originals with why each stays.
type originalFold struct {
	ID, Title string
	Open      bool
	Rows      []originals.Match
	Cut       cut
}

// originalGroups are the folded groups: the text of each and its field.
var originalGroups = []struct {
	title, field string
	of           func(originals.Review) []originals.Match
}{
	{"originals.unchecked", "ungeprueft", func(r originals.Review) []originals.Match { return r.Unchecked }},
	{"originals.unsure", "unsicher", func(r originals.Review) []originals.Match { return r.Unsure }},
	{"originals.nobook", "ohne", func(r originals.Review) []originals.Match { return r.NoBook }},
	{"originals.failed", "gefallen", func(r originals.Review) []originals.Match { return r.Failed }},
}

func (s *server) originalsPage(w http.ResponseWriter, r *http.Request) {
	// The run first: one that ends meanwhile must not leave its originals here
	// as if they were still to go.
	run := s.care.Retiring()
	review, err := s.backup.Review()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	params := r.URL.Query()
	data := originalsData{Review: review, Why: params.Get(refusedField), Run: run, None: params.Get(tickField) == tickNone}
	if !data.Run.Running && data.CanMove {
		if data.Stand, err = s.care.RetiredIn(data.Run.Run); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if params.Get(againField) != againOn {
		data.Again = againOn
	}
	params.Del(refusedField) // told once
	var rows []originals.Match
	rows, data.Cut = cutRows(params, pageField, listAnchor, review.Ready)
	data.Rows = originalRows(rows)
	for _, one := range review.Ready {
		data.Size += one.Size
	}
	for _, group := range originalGroups {
		all := group.of(review)
		data.Total += len(all)
		if len(all) == 0 {
			continue
		}
		rows, part := cutRows(params, group.field, "#"+group.field, all)
		data.Folds = append(data.Folds, originalFold{ID: group.field, Title: group.title, Open: params.Has(group.field), Rows: rows, Cut: part})
	}
	data.Total += len(review.Ready)
	_, one := refusedAsked[data.Why]
	if _, many := runRefused[data.Why]; !one && !many {
		data.Why = ""
	}
	if names := s.books.Names(); len(names) > 0 {
		data.Care = carePath(names[0])
	}
	s.render(w, r, "originale", "originals.title", data)
}

func (s *server) checkAll(w http.ResponseWriter, r *http.Request) {
	if err := s.backup.AskOriginals(); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, originalsPath, http.StatusSeeOther)
}

func (s *server) stopCheck(w http.ResponseWriter, r *http.Request) {
	s.backup.StopOriginals()
	http.Redirect(w, r, originalsPath, http.StatusSeeOther)
}

// originalsState is how far the check is, or else whether backup is read or an
// original is moved, and then what failed.
func (s *server) originalsState(w http.ResponseWriter, r *http.Request) {
	review, err := s.backup.Review()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if r.URL.Query().Has(retireRun) {
		now := s.care.Retiring()
		answerState(w, scanState{Running: now.Running, Read: now.Seen(), Total: now.Total, Err: noteSaid(now.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))})
		return
	}
	out := scanState{Running: review.Reading || len(review.Moving) > 0}
	if !out.Running {
		out.Err = failedSaid(i18n.Pick(r.Header.Get("Accept-Language")), review)
	}
	if r.URL.Query().Has(checkRun) {
		p := review.Checking
		out = scanState{Running: p.Running, Read: p.Read, Total: p.Total, Err: noteSaid(p.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

// failedSaid is why backup was not read or an original stayed, "" if neither.
func failedSaid(lang i18n.Lang, review originals.Review) string {
	switch {
	case review.ReadErr != "":
		return noteSaid(review.ReadErr).in(lang)
	case review.Refused != nil:
		return i18n.T(lang, "originals.kept", review.Refused.Name) + " " + refusedText(lang, *review.Refused)
	}
	return ""
}

// retire asks whether to move an original to the trash; only the form of that
// question, sent with confirm, queues it.
func (s *server) retire(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	name := r.PostFormValue(nameField)
	shown := originals.BookAt{Library: r.PostFormValue(libraryField), Folder: r.PostFormValue(originalFolderField)}
	if r.PostFormValue("confirm") == confirmed {
		s.toOriginals(w, r, s.backup.AskRetire(name, shown))
		return
	}

	if !s.backup.Writes() {
		s.toOriginals(w, r, books.ErrReadOnly) // no question about what is refused
		return
	}
	match, err := s.backup.Retirable(name)
	if err != nil {
		s.toOriginals(w, r, err)
		return
	}
	s.render(w, r, "buchfrage", "nav.upkeep", askOriginal(match))
}

// toOriginals goes back to the list; a known reason is told there.
func (s *server) toOriginals(w http.ResponseWriter, r *http.Request, err error) {
	to := originalsPath
	for why, known := range refusedAsked {
		if errors.Is(err, known) {
			to += "?" + url.Values{refusedField: {why}}.Encode()
			err = nil
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// bytesSaid is a size in the language of the page.
type bytesSaid int64

func (b bytesSaid) in(lang i18n.Lang) string { return size(lang, int64(b)) }

// askOriginal is the question about one original.
func askOriginal(match originals.Match) question {
	book := match.Books[0]
	from := model.Place{Root: model.RootBackup, Rel: match.Name}.String()
	return question{Title: say{Key: "originals.confirm", Args: []any{match.Name}},
		Text:   joined{say{Key: "originals.confirm.book", Args: []any{book.Folder, bytesSaid(match.Size)}}},
		Names:  []named{{Name: match.Name, From: from, To: model.Place{Root: model.RootTrash}.String()}},
		Action: originalsPath + "/wegraeumen", Leave: originalsPath, Yes: "originals.yes", Risk: riskTrash, Safe: "originals.safe",
		Fields: []formValue{{nameField, match.Name}, {libraryField, book.Library}, {originalFolderField, book.Folder}}}
}

// whyKept is why a folded original stays.
func whyKept(lang i18n.Lang, m originals.Match) string {
	switch {
	case m.Check == originals.CheckFailed && m.Failed == model.CheckUnreadable:
		return i18n.T(lang, "originals.failed.unreadable", m.File)
	case m.Check == originals.CheckFailed:
		return i18n.T(lang, "originals.failed."+string(m.Failed))
	case m.Why == "" && m.Check == originals.CheckStale:
		return i18n.T(lang, "originals.stale")
	case m.Why == "":
		return i18n.T(lang, "originals.new")
	}
	return i18n.T(lang, "originals.why."+string(m.Why))
}

// refusedText is why the last original was not moved, for the callout.
func refusedText(lang i18n.Lang, one originals.Refusal) string {
	if one.Err != "" {
		return noteSaid(one.Err).in(lang)
	}
	return i18n.T(lang, "originals.refused."+string(one.Why))
}
