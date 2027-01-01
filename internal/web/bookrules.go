package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/services/setup"
)

// bookRulesPath is the page of the path rules of one library of audiobooks.
const bookRulesPath = setupPath + "/buchregeln"

type bookRulesData struct {
	Number int
	Name   string // of the library
	Text   string
	Stamp  string
	Wrong  string // why the rules do not work
	Stale  bool   // others were there by now; nothing was taken
}

// Open says whether the text shows at once: it has to be looked at.
func (d bookRulesData) Open() bool { return d.Wrong != "" || d.Stale }

func (s *server) bookRulesPage(w http.ResponseWriter, r *http.Request) {
	number, err := strconv.Atoi(r.URL.Query().Get("nummer"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.showBookRules(w, r, http.StatusOK, bookRulesData{Number: number})
}

// showBookRules shows the rules of the draft, or those sent.
func (s *server) showBookRules(w http.ResponseWriter, r *http.Request, status int, data bookRulesData) {
	rules, name, err := s.Setup.BookRules(data.Number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Name = name
	if data.Text == "" {
		data.Text, data.Stamp = rules.Text, rules.Stamp
	}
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
	data := bookRulesData{Number: number, Text: sent.Text, Stamp: sent.Stamp}
	err = s.Setup.StageBookRules(number, r.PostForm.Get("name"), sent.Text, sent.Stamp)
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
