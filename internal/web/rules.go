package web

import (
	"errors"
	"net/http"
	"strings"

	"kontor/internal/services/library"
	"kontor/internal/services/setup"
	"kontor/internal/settings"
)

// The page that tries path rules on the library (S-02) and stages them for
// kontor.yaml (S-01). It moves no file.
const (
	rulesPath  = "/einstellungen/pfade"
	rulesStage = "/einstellungen/pfade-speichern"
	rulesField = "regeln"
	triedField = "probiert" // the rules the shown result is of
	stampField = "stand"    // what a form started from; the tags use it too
	rulesLimit = 1 << 17
)

type rulesData struct {
	Text     string // in the form
	Tried    string // the text the stage button was shown for
	Edited   bool   // and it was changed since; nothing was staged
	Stamp    string // of the rules it started from; "": they cannot be staged
	Waits    bool   // kontor.yaml has other rules than those in use
	Unread   bool   // the rules in kontor.yaml could not be read
	Stale    bool   // kontor.yaml was changed since; nothing was staged
	Broken   string // why kontor.yaml does not work by itself and nothing was staged, or ""
	Dropped  bool   // the draft no longer fitted kontor.yaml; nothing was staged
	Wrong    string // why the rules do not work, or ""
	Done     bool
	Counting bool // the examples are not there yet
	Move     bool // albums can be moved now
	library.Trial
	Rest int // of Moves, not listed
}

// Fits is how many albums are where the other rules want them, and FitsNow
// where today's do.
func (d rulesData) Fits() int    { return d.Albums - d.Off }
func (d rulesData) FitsNow() int { return d.Albums - d.OffNow }

// Open tells whether the text of the rules shows at once: the owner works on it.
func (d rulesData) Open() bool { return d.Done || d.Stale || d.Dropped || d.Wrong != "" }

// status is that of the page: nothing was staged as the draft is gone or
// kontor.yaml is broken.
func (d rulesData) status() int {
	if d.Broken != "" || d.Dropped && d.Tried != "" {
		return http.StatusConflict
	}
	return http.StatusOK
}

func (s *server) rulesPage(w http.ResponseWriter, r *http.Request) {
	data, ok := s.startRules(w, r, s.Library.RulesText)
	if !ok {
		return
	}
	// Rules that do not work have no examples; trying them says why.
	var err error
	data.Shown, err = s.Library.Shown(data.Text)
	data.Counting = errors.Is(err, library.ErrCounting)
	if err != nil && !data.Counting && !errors.Is(err, library.ErrRules) {
		s.fail(w, r, err)
		return
	}
	s.renderRules(w, r, data)
}

// renderRules shows the page of the rules of the music, with the move where
// albums can be moved.
func (s *server) renderRules(w http.ResponseWriter, r *http.Request, data rulesData) {
	data.Move = s.AlbumCare.CanRun()
	s.renderAs(w, r, data.status(), "regeln", "rules.title", data)
}

// startRules is the form of a page of rules before anything was sent; false if
// it answered.
func (s *server) startRules(w http.ResponseWriter, r *http.Request, read func() (library.RuleText, error)) (rulesData, bool) {
	// The rules show even while kontor.yaml does not work; staging tells that.
	_, dropped, _ := s.Setup.Fitted()
	text, err := read()
	if err != nil {
		s.fail(w, r, err)
		return rulesData{}, false
	}
	return rulesData{Text: text.Text, Stamp: text.Stamp, Waits: text.Waits, Unread: text.Unread, Dropped: dropped}, true
}

// rulesForm reads what was sent; false if it did not do, then it answered.
func rulesForm(w http.ResponseWriter, r *http.Request) (rulesData, bool) {
	if !readForm(w, r, rulesLimit) {
		return rulesData{}, false
	}
	text := func(field string) string { return strings.ReplaceAll(r.PostForm.Get(field), "\r\n", "\n") }
	return rulesData{Text: text(rulesField), Tried: text(triedField), Stamp: r.PostForm.Get(stampField)}, true
}

// ruleStage is how one page of rules stages and what it shows when it did not.
type ruleStage struct {
	path  string // of the page
	stage func(text, stamp string) error
	tried func(rulesData) // shows what they would do
	show  func(rulesData) // shows the form and why nothing was staged
}

// stageTried stages rules that were tried for kontor.yaml. Others than those
// are tried first: the owner sees what they do before staging them.
func (s *server) stageTried(w http.ResponseWriter, r *http.Request, page ruleStage) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	if data.Text != data.Tried {
		data.Edited = true
		page.tried(data)
		return
	}
	// What was typed stays in the form.
	_, dropped, broken := s.Setup.Fitted()
	if dropped {
		data.Dropped = true
		page.show(data)
		return
	}
	// A kontor.yaml that is broken is no reason to stop: these rules may mend it.
	err := page.stage(data.Text, data.Stamp)
	switch {
	case errors.Is(broken, setup.ErrBroken) && (errors.Is(err, setup.ErrRefused) || errors.Is(err, setup.ErrUnread)):
		// Rules that do not work had failed before, or fit into no file.
		data.Broken = brokenBy(broken)
		page.tried(data)
		return
	case errors.Is(err, library.ErrRules):
		data.Wrong = reasonOf(err, library.ErrRules)
	case errors.Is(err, library.ErrOutdated):
		data.Stale = true
	case err != nil:
		s.fail(w, r, err)
		return
	default:
		http.Redirect(w, r, page.path, http.StatusSeeOther)
		return
	}
	page.show(data)
}

func (s *server) stageRules(w http.ResponseWriter, r *http.Request) {
	s.stageTried(w, r, ruleStage{
		path:  rulesPath,
		stage: s.Library.StageRules,
		tried: func(data rulesData) { s.showTried(w, r, data) },
		show:  func(data rulesData) { s.renderRules(w, r, data) },
	})
}

// brokenBy is what is wrong with kontor.yaml, in the words of an ErrBroken.
func brokenBy(err error) string {
	_, why, _ := strings.Cut(err.Error(), setup.ErrRefused.Error())
	// The section of the page is not at fault.
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(why), settings.ErrSection.Error()))
}

// reasonOf is what is wrong in the words of an error, without those of the error
// it was refused as.
func reasonOf(err, as error) string {
	return strings.TrimSpace(strings.TrimPrefix(err.Error(), as.Error()))
}

func (s *server) tryRules(w http.ResponseWriter, r *http.Request) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	s.showTried(w, r, data)
}

// tried takes in how trying the rules went; false if it answered.
func (s *server) tried(w http.ResponseWriter, r *http.Request, data *rulesData, err error) bool {
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = reasonOf(err, library.ErrRules)
	case err != nil:
		s.fail(w, r, err)
		return false
	default:
		data.Done = true
	}
	return true
}

// showTried shows what the rules of the form would do.
func (s *server) showTried(w http.ResponseWriter, r *http.Request, data rulesData) {
	found, err := s.Library.Try(data.Text)
	if !s.tried(w, r, &data, err) {
		return
	}
	data.Trial = found // empty when the rules do not work
	data.Moves = found.Moves[:min(len(found.Moves), upkeepRows)]
	data.Rest = len(found.Moves) - len(data.Moves)
	s.renderRules(w, r, data)
}
