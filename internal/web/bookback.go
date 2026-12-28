package web

import (
	"net/http"
	"strconv"

	"kontor/internal/model"
)

// runField is the number of the run to take back.
const runField = "durchgang"

// backData is a run that can be taken back: the button, or the page that asks.
type backData struct {
	Library string
	Run     int64
	Changes []model.Change // that stand; none: there is no button
}

// Moves says whether the run put books into other folders.
func (b backData) Moves() bool { return b.Changes[0].Kind == model.ChangeMove }

func (s *server) backOf(library string, run int64) (backData, error) {
	stand, err := s.care.Back(library, run)
	return backData{Library: library, Run: run, Changes: stand}, err
}

// runBack is how a page takes back a run: it asks first, and only the form of
// that question, sent with confirm, queues it.
type runBack struct {
	queue func(run int64) error
	ask   func(run int64) (question, error) // an error if nothing can go back
	leave func(err error)                   // once queued, or refused with err
	show  func(ask question)
}

func (s *server) takeRun(w http.ResponseWriter, r *http.Request, how runBack) {
	if !readForm(w, r, formLimit) {
		return
	}
	run, err := strconv.ParseInt(r.PostFormValue(runField), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.PostFormValue("confirm") == confirmed {
		how.leave(how.queue(run))
		return
	}

	ask, err := how.ask(run)
	if err != nil {
		how.leave(err)
		return
	}
	how.show(ask)
}

// undoRun takes back a run of books. How far it is the maintenance page says.
func (s *server) undoRun(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	// A run over originals is in several libraries: it goes back as a whole. What
	// is no number takeRun refuses.
	if run, err := strconv.ParseInt(r.PostFormValue(runField), 10, 64); err == nil {
		stand, err := s.care.RetiredIn(run)
		if err != nil {
			s.fail(w, err)
			return
		}
		if len(stand) > 0 {
			s.retireBack(w, r)
			return
		}
	}

	library := r.PathValue("library")
	s.takeRun(w, r, runBack{
		queue: func(run int64) error { return s.care.AskBack(library, run) },
		ask: func(run int64) (question, error) {
			back, err := s.backOf(library, run)
			if err == nil && len(back.Changes) == 0 {
				err = s.care.NoBack(library)
			}
			if err != nil {
				return question{}, err
			}
			return s.askRun(back)
		},
		leave: func(err error) { s.toCare(w, r, library, nil, err) },
		show:  func(ask question) { s.render(w, r, "buchfrage", "nav.upkeep", ask) },
	})
}

// askRun is the question about all that stands of a run.
func (s *server) askRun(back backData) (question, error) {
	ask := question{Title: say{Key: "care.back.title"}, Text: joined{say{Key: "care.back.count", Args: []any{len(back.Changes)}}, libraryName(back.Library)},
		Warn: []said{say{Key: "care.back.warn"}}, Action: carePath(back.Library) + "/zuruecknehmen", Leave: carePath(back.Library),
		Fields: []formValue{{runField, strconv.FormatInt(back.Run, 10)}}, Yes: "care.back.yes", Safe: "history.safe"}
	if back.Moves() {
		ask.Warn = append(ask.Warn, say{Key: "care.folder.slow"})
	}
	for _, c := range back.Changes {
		one := named{Name: c.Title, Link: changePath(c.ID), From: libraryPlace(c.Folder)}
		if c.Replaces != "" {
			one.To = libraryPlace(c.Replaces)
		}
		ask.Names = append(ask.Names, one)
	}

	newer, err := s.care.Newer(back.Library, back.Changes)
	if err == nil {
		ask.Newer, err = s.rowOf(newer)
	}
	return ask, err
}
