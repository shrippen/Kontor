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
	s.goOn(w, r, fakesList, s.Library.HideFake(r.PostFormValue(folderField)))
}

func (s *server) showFakes(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, fakesList, s.Library.ShowFakes())
}
