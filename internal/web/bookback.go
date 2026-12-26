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

// undoRun shows the page that asks whether to take back all of a run; only its
// form, sent with confirm, queues it. How far it is the maintenance page says.
func (s *server) undoRun(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	run, err := strconv.ParseInt(r.PostFormValue(runField), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// A run over originals is in several libraries: it goes back as a whole.
	if stand, err := s.care.RetiredIn(run); err != nil {
		s.fail(w, err)
		return
	} else if len(stand) > 0 {
		s.retireBack(w, r)
		return
	}
	library := r.PathValue("library")
	if r.PostFormValue("confirm") == confirmed {
		s.toCare(w, r, library, nil, s.care.AskBack(library, run))
		return
	}

	back, err := s.backOf(library, run)
	if err == nil && len(back.Changes) == 0 {
		err = s.care.NoBack(library)
	}
	if err != nil {
		s.toCare(w, r, library, nil, err)
		return
	}
	ask, err := s.askRun(back)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "buchfrage", "nav.upkeep", ask)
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
