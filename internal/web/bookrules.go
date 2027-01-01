package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/services/setup"
	"kontor/internal/settings"
)

// bookRulesPath is the page of the path rules of one library of audiobooks.
const bookRulesPath = setupPath + "/buchregeln"

type bookRulesData struct {
	Number  int
	Name    string // of the library
	Text    string
	Stamp   string
	Wrong   string // why the rules do not work
	Dropped bool   // the draft no longer fitted kontor.yaml
	Shared  bool   // they lean on another place of the file: no form
	Stale   bool   // others were there by now; nothing was taken
	Broken  string // why kontor.yaml does not work by itself and nothing was taken, or ""
}

// Open says whether the text shows at once: it has to be looked at.
func (d bookRulesData) Open() bool { return d.Wrong != "" || d.Stale || d.Broken != "" }

func (s *server) bookRulesPage(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.URL.Query().Get("nummer"))
	if err != nil {
		notFound(w, r)
		return
	}
	s.showBookRules(w, r, http.StatusOK, bookRulesData{Number: number})
}

// showBookRules shows the rules of the draft, or those sent. Those sent stay with
// the name they were sent for: the number may be another library's by now.
func (s *server) showBookRules(w http.ResponseWriter, r *http.Request, status int, data bookRulesData) {
	// A broken kontor.yaml has no rules to read: only those sent are shown.
	if data.Broken != "" {
		s.renderBookRules(w, r, status, data)
		return
	}
	_, dropped, err := s.Setup.Fitted()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Dropped = data.Dropped || dropped
	rules, name, err := s.Setup.BookRules(data.Number)
	// The library was new in the draft.
	if data.Dropped && errors.Is(err, setup.ErrNoLibrary) {
		s.showSetup(w, r, string(settings.TopicBooks), nil, setupData{Trouble: "setup.dropped", Status: http.StatusConflict})
		return
	}
	data.Shared = errors.Is(err, settings.ErrSection)
	if err != nil && !data.Shared {
		s.fail(w, r, err)
		return
	}
	data.Name = cmp.Or(data.Name, name)
	if data.Text == "" {
		data.Text, data.Stamp = rules.Text, rules.Stamp
	}
	s.renderBookRules(w, r, status, data)
}

// renderBookRules writes the page of what data holds.
func (s *server) renderBookRules(w http.ResponseWriter, r *http.Request, status int, data bookRulesData) {
	s.show(w, r, status, view{Page: "buchregeln", Title: "rules.title", Data: data, Scan: s.Library.Progress()})
}

func (s *server) stageBookRules(w http.ResponseWriter, r *http.Request) {
	sent, ok := rulesForm(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.PostForm.Get("nummer"))
	if err != nil {
		number = -1 // there is none
	}
	data := bookRulesData{Number: number, Name: r.PostForm.Get("name"), Text: sent.Text, Stamp: sent.Stamp}
	_, dropped, err := s.Setup.Fitted()
	// What was typed stays in the form.
	if errors.Is(err, setup.ErrBroken) {
		data.Broken = brokenBy(err)
		s.showBookRules(w, r, http.StatusConflict, data)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if dropped {
		data.Dropped = true
		s.showBookRules(w, r, http.StatusConflict, data)
		return
	}
	err = s.Setup.StageBookRules(number, data.Name, sent.Text, sent.Stamp)
	switch {
	case errors.Is(err, setup.ErrRefused):
		data.Wrong = strings.TrimSpace(strings.TrimPrefix(err.Error(), setup.ErrRefused.Error()))
		s.showBookRules(w, r, http.StatusBadRequest, data)
	case errors.Is(err, setup.ErrOutdated):
		data.Stale = true
		s.showBookRules(w, r, http.StatusConflict, data)
	case err != nil:
		s.fail(w, r, err)
	default:
		http.Redirect(w, r, bookRulesPath+"?"+url.Values{"nummer": {strconv.Itoa(number)}}.Encode(), http.StatusSeeOther)
	}
}
