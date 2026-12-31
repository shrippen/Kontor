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
	s.goOn(w, r, heardList, s.Library.HideHeard(r.PostFormValue(folderField)))
}

func (s *server) showHeard(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, heardList, s.Library.ShowHeard())
}
