package web

import (
	"math"
	"net/http"

	"kontor/internal/services/concerts"
)

// The page of announced concerts (#378).
const (
	concertsPath = "/konzerte"
	concertRows  = 100 // on one page
)

// concertsData is that page.
type concertsData struct {
	concerts.Overview
	Rows  []concertRow
	Pages cut
}

// Within is the radius in whole km.
func (d concertsData) Within() int { return int(math.Round(d.Radius)) }

type concertRow struct {
	concerts.Concert
	Km int
}

func concertRowOf(c concerts.Concert) concertRow {
	return concertRow{Concert: c, Km: int(math.Round(c.Distance))}
}

func (s *server) concertRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+concertsPath, s.concertsPage)
	mux.HandleFunc("POST "+concertsPath+"/suchen", s.concertsNow)
}

func (s *server) concertsPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Concerts.Overview()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := concertsData{Overview: found}
	shown, pages := cutList(found.Concerts, concertRows, pageAddress(r.URL.Query(), pageField, ""))
	data.Pages = pages
	for _, c := range shown {
		data.Rows = append(data.Rows, concertRowOf(c))
	}
	s.render(w, r, "konzerte", string(menuConcerts), data)
}

func (s *server) concertsNow(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, concertsPath, s.Concerts.Ask())
}
