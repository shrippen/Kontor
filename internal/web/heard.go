package web

import (
	"net/http"

	"kontor/internal/model"
)

// The albums that sound like other recordings than tagged can be taken off
// their list, and all brought back.
const (
	hideHeardPath = "/wartung/klang/ausblenden"
	showHeardPath = "/wartung/klang/einblenden"
	heardList     = "/wartung?art=" + string(model.HintSound) + "#liste"
)

func (s *server) hideHeard(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := s.library.HideHeard(r.PostFormValue("folder")); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, heardList, http.StatusSeeOther)
}

func (s *server) showHeard(w http.ResponseWriter, r *http.Request) {
	if err := s.library.ShowHeard(); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, heardList, http.StatusSeeOther)
}
