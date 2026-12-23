package web

import (
	"errors"
	"net/http"
	"strings"

	"kontor/internal/services/library"
)

// The page that tries path rules on the library (S-02). It changes nothing,
// neither files nor kontor.yaml.
const (
	rulesPath  = "/wartung/regeln"
	rulesField = "regeln"
	rulesLimit = 1 << 17
)

type rulesData struct {
	Text  string // in the form
	Wrong string // why the rules do not work, or ""
	Done  bool
	library.Trial
	Rest int // of Moves, not listed
}

// Fits is how many albums are where the other rules want them, and FitsNow
// where today's do.
func (d rulesData) Fits() int    { return d.Albums - d.Off }
func (d rulesData) FitsNow() int { return d.Albums - d.OffNow }

func (s *server) rulesPage(w http.ResponseWriter, r *http.Request) {
	text, err := s.library.RulesText()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "regeln", "rules.title", rulesData{Text: text})
}

func (s *server) tryRules(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, rulesLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	data := rulesData{Text: strings.ReplaceAll(r.PostForm.Get(rulesField), "\r\n", "\n")}
	found, err := s.library.Try(data.Text)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = strings.TrimSpace(strings.TrimPrefix(err.Error(), library.ErrRules.Error()))
	case err != nil:
		s.fail(w, err)
		return
	default:
		data.Done, data.Trial = true, found
		data.Moves = found.Moves[:min(len(found.Moves), upkeepRows)]
		data.Rest = len(found.Moves) - len(data.Moves)
	}
	s.render(w, r, "regeln", "rules.title", data)
}
