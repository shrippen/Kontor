package web

import (
	"net/http"

	"kontor/internal/model"
)

// The page of the albums whose entry at MusicBrainz changed (Z-03).
const revisedPath = "/wartung/eintraege"

type revisedData struct {
	Rows  []model.Revised
	All   int // albums that differ
	Asked int // of Known
	Known int // albums with an entry

	Sure bool // all of the music is known: the page may say nothing differs
}

// Rest is how many albums are not listed.
func (d revisedData) Rest() int { return d.All - len(d.Rows) }

func (s *server) revisedPage(w http.ResponseWriter, r *http.Request) {
	// Asked first: a scan that ends meanwhile must not vouch for older rows.
	gaps, err := s.library.Gaps()
	if err != nil {
		s.fail(w, err)
		return
	}
	all, err := s.library.Revised()
	if err != nil {
		s.fail(w, err)
		return
	}
	data := revisedData{Rows: all[:min(len(all), upkeepRows)], All: len(all)}
	if data.Asked, data.Known, err = s.library.AskedRevised(); err != nil {
		s.fail(w, err)
		return
	}
	data.Sure = gaps.Known()
	s.render(w, r, "eintraege", "revised.title", data)
}

func (s *server) hideRevised(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if err := s.library.HideRevised(r.PostFormValue(folderField)); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, revisedPath, http.StatusSeeOther)
}
