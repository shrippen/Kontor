package web

import (
	"net/http"

	"kontor/internal/model"
)

// The page of the albums whose entry at MusicBrainz changed (Z-03).
const revisedPath = "/wartung/eintraege"

const revisedShow = revisedPath + "/einblenden"

// changesShown is how many changes of an album show before the others fold.
const changesShown = 3

type revisedData struct {
	Rows  []revisedRow
	All   int // albums that differ
	Asked int // of Known
	Known int // albums with an entry

	Hidden int  // albums whose differences are hidden
	Sure   bool // all of the music is known: the page may say nothing differs
}

// Rest is how many albums are not listed.
func (d revisedData) Rest() int { return d.All - len(d.Rows) }

// revisedRow is an album with the changes that show, and those that fold.
type revisedRow struct {
	model.Revised
	Shown, Folded []model.Revision
}

func (s *server) revisedPage(w http.ResponseWriter, r *http.Request) {
	// Asked first: a scan that ends meanwhile must not vouch for older rows.
	gaps, err := s.Library.Gaps()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	all, err := s.Library.Revised()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := revisedData{All: len(all)}
	for _, album := range all[:min(len(all), upkeepRows)] {
		at := min(len(album.Changes), changesShown)
		data.Rows = append(data.Rows, revisedRow{Revised: album, Shown: album.Changes[:at], Folded: album.Changes[at:]})
	}
	if data.Asked, data.Known, err = s.Library.AskedRevised(); err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Hidden, err = s.Library.HiddenRevised(); err != nil {
		s.fail(w, r, err)
		return
	}
	data.Sure = gaps.Known()
	s.render(w, r, "eintraege", "revised.title", data)
}

func (s *server) hideRevised(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := s.Library.HideRevised(r.PostFormValue(folderField)); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, revisedPath, http.StatusSeeOther)
}

func (s *server) showRevised(w http.ResponseWriter, r *http.Request) {
	if err := s.Library.ShowRevised(); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, revisedPath, http.StatusSeeOther)
}
