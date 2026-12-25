package web

import (
	"errors"
	"net/http"
	"strings"

	"kontor/internal/services/library"
)

// The page that tries path rules on the library (S-02) and writes them into
// kontor.yaml (S-01). It moves no file.
const (
	rulesPath  = "/wartung/regeln"
	rulesSave  = "/wartung/regeln-speichern"
	rulesField = "regeln"
	triedField = "probiert" // the rules the shown result is of
	stampField = "stand"    // what a form started from; the tags use it too
	rulesLimit = 1 << 17
)

type rulesData struct {
	Text     string // in the form
	Tried    string // the text the save button was shown for
	Edited   bool   // and it was changed since; nothing was saved
	Stamp    string // of the rules it started from; "": they cannot be saved
	Waits    bool   // kontor.yaml has other rules than those in use
	Unread   bool   // the rules in kontor.yaml could not be read
	Stale    bool   // kontor.yaml was changed since; nothing was saved
	Wrong    string // why the rules do not work, or ""
	Done     bool
	Counting bool // the example is not there yet
	library.Trial
	Rest int // of Moves, not listed
}

// Fits is how many albums are where the other rules want them, and FitsNow
// where today's do.
func (d rulesData) Fits() int    { return d.Albums - d.Off }
func (d rulesData) FitsNow() int { return d.Albums - d.OffNow }

// Open tells whether the text of the rules shows at once: the owner works on it.
func (d rulesData) Open() bool { return d.Done || d.Stale || d.Wrong != "" }

func (s *server) rulesPage(w http.ResponseWriter, r *http.Request) {
	text, err := s.library.RulesText()
	if err != nil {
		s.fail(w, err)
		return
	}
	data := rulesData{Text: text.Text, Stamp: text.Stamp, Waits: text.Waits, Unread: text.Unread}
	// Rules that do not work have no example; trying them says why.
	data.Example, err = s.library.Example(text.Text)
	data.Counting = errors.Is(err, library.ErrCounting)
	if err != nil && !data.Counting && !errors.Is(err, library.ErrRules) {
		s.fail(w, err)
		return
	}
	s.render(w, r, "regeln", "rules.title", data)
}

// rulesForm reads what was sent; false if it was too much.
func rulesForm(w http.ResponseWriter, r *http.Request) (rulesData, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, rulesLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return rulesData{}, false
	}
	text := func(field string) string { return strings.ReplaceAll(r.PostForm.Get(field), "\r\n", "\n") }
	return rulesData{Text: text(rulesField), Tried: text(triedField), Stamp: r.PostForm.Get(stampField)}, true
}

// saveRules writes rules that were tried into kontor.yaml. Others than those
// are tried first: the owner sees what they do before saving them.
func (s *server) saveRules(w http.ResponseWriter, r *http.Request) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	if data.Text != data.Tried {
		data.Edited = true
		s.showTried(w, r, data)
		return
	}
	err := s.library.SaveRules(data.Text, data.Stamp)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
	case errors.Is(err, library.ErrOutdated):
		data.Stale = true
	case err != nil:
		s.fail(w, err)
		return
	default:
		http.Redirect(w, r, rulesPath, http.StatusSeeOther)
		return
	}
	s.render(w, r, "regeln", "rules.title", data)
}

// whyWrong is what is wrong with rules, in the words of the error.
func whyWrong(err error) string {
	return strings.TrimSpace(strings.TrimPrefix(err.Error(), library.ErrRules.Error()))
}

func (s *server) tryRules(w http.ResponseWriter, r *http.Request) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	s.showTried(w, r, data)
}

// showTried shows what the rules of the form would do.
func (s *server) showTried(w http.ResponseWriter, r *http.Request, data rulesData) {
	found, err := s.library.Try(data.Text)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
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
