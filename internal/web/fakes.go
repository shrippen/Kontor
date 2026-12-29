package web

import (
	"net/http"

	"kontor/internal/model"
)

// The albums that look made from lossy files can be taken off their list, and
// all brought back.
const (
	hideFakePath  = "/wartung/umgewandelt/ausblenden"
	showFakesPath = "/wartung/umgewandelt/einblenden"
	fakesList     = "/wartung?art=" + string(model.HintFake) + "#liste"
)

func (s *server) hideFake(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := s.library.HideFake(r.PostFormValue("folder")); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, fakesList, http.StatusSeeOther)
}

func (s *server) showFakes(w http.ResponseWriter, r *http.Request) {
	if err := s.library.ShowFakes(); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, fakesList, http.StatusSeeOther)
}
