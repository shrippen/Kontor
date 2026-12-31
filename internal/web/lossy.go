package web

import (
	"net/http"

	"kontor/internal/model"
)

// The albums a better copy could be fetched of (Z-12).
const (
	lossyPath = "/wartung/qualitaet"
	lossyList = lossyPath + "#liste"
)

type lossyData struct {
	Rows     []model.Lossy
	All      int // albums on the list
	Listed   cut
	Hidden   int
	Ready    bool // a plugin can search and fetch
	ReadOnly bool
}

func (s *server) lossyPage(w http.ResponseWriter, r *http.Request) {
	rows, hidden, err := s.Library.Lossy()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := lossyData{All: len(rows), Hidden: hidden, Ready: s.Fetch.Ready(), ReadOnly: s.Fetch.ReadOnly()}
	data.Rows, data.Listed = upkeepPage(r, lossyPath, "", rows)
	s.render(w, r, "qualitaet", "lossy.title", data)
}

func (s *server) hideLossy(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	s.goOn(w, r, lossyList, s.Library.HideLossy(r.PostFormValue(folderField)))
}

func (s *server) showLossy(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, lossyList, s.Library.ShowLossy())
}
