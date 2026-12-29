package web

import (
	"net/http"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/discover"
)

// The page of what the library lacks and could get (#285).
const discoverPath = "/entdecken"

// discoverData is that page.
type discoverData struct {
	discover.Overview
	CanFetch bool
}

func (s *server) discoverRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+discoverPath, s.discoverPage)
	mux.HandleFunc("POST "+discoverPath+"/suchen", s.discoverNow)
	mux.HandleFunc("POST "+discoverPath+"/ausblenden", s.hideFind(s.Finds.Hide))
	mux.HandleFunc("POST "+discoverPath+"/einblenden", s.hideFind(s.Finds.Show))
}

func (s *server) discoverPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Finds.Overview()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "entdecken", string(menuFinds), discoverData{Overview: found, CanFetch: s.Fetch.Ready()})
}

func (s *server) discoverNow(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, discoverPath, s.Finds.Ask())
}

// hideFind puts a suggestion aside, or takes that back.
func (s *server) hideFind(do func(model.Hidden) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !readForm(w, r, formLimit) {
			return
		}
		h := model.Hidden{Kind: model.HiddenKind(r.PostFormValue(kindField)), ID: r.PostFormValue(idField), Name: r.PostFormValue(nameField)}
		s.goOn(w, r, discoverPath, do(h))
	}
}

// series names several: "Ann, Bo and Cy".
func series(lang i18n.Lang, names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " " + i18n.T(lang, "discover.and") + " " + names[last]
}
