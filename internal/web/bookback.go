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
	Newer   int64          // the change that had better go back first, or 0
}

// Moves says whether the run put books into other folders.
func (b backData) Moves() bool { return b.Changes[0].Kind == model.ChangeMove }

func (s *server) backOf(library string, run int64) (backData, error) {
	stand, err := s.books.Back(library, run)
	return backData{Library: library, Run: run, Changes: stand}, err
}

// undoRun shows the page that asks whether to take back all of a run; only its
// form, sent with confirm, queues it. How far it is the maintenance page says.
func (s *server) undoRun(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	run, err := strconv.ParseInt(r.PostFormValue(runField), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	library := r.PathValue("library")
	if r.PostFormValue("confirm") == confirmed {
		s.toCare(w, r, library, nil, s.books.AskBack(library, run))
		return
	}

	back, err := s.backOf(library, run)
	if err == nil && len(back.Changes) == 0 {
		err = s.books.NoBack(library)
	}
	if err == nil {
		back.Newer, err = s.books.Newer(library, back.Changes)
	}
	if err != nil {
		s.toCare(w, r, library, nil, err)
		return
	}
	s.render(w, r, "durchgang", "nav.history", back)
}
