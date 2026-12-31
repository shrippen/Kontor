package web

import (
	"net/http"
	"time"
)

// What the page "Konzerte" shows (#378). It reads the database alone and starts
// no search. The place of the owner is not sent, but venues and distances tell
// roughly where it is, to whoever holds a token that reads.

type apiConcerts struct {
	apiList
	On        bool         `json:"on"`
	Searching bool         `json:"searching"`
	Ran       bool         `json:"ran"`
	Asked     time.Time    `json:"asked,omitzero"`
	Tickets   bool         `json:"ticketmaster"`
	Artists   int          `json:"artists"`
	Radius    int          `json:"radius_km"`
	Unplaced  int          `json:"unplaced"`
	Troubles  []apiTrouble `json:"troubles"`
}

type apiConcert struct {
	ArtistID string           `json:"artist_id"`
	Artist   string           `json:"artist"`
	Title    string           `json:"title"`
	Date     string           `json:"date"`
	Time     string           `json:"time"`
	Venue    string           `json:"venue"`
	City     string           `json:"city"`
	Country  string           `json:"country"`
	Distance int              `json:"distance_km"`
	Status   string           `json:"status"`
	Watched  bool             `json:"watched"`
	Heard    bool             `json:"heard"`
	Links    []apiConcertLink `json:"links"`
}

type apiConcertLink struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

func (s *server) apiConcerts(w http.ResponseWriter, r *http.Request) {
	found, err := s.Concerts.Overview()
	if err != nil {
		apiFail(w, err)
		return
	}
	var items []apiConcert
	for _, c := range found.Concerts {
		row := concertRowOf(c)
		links := []apiConcertLink{}
		for _, l := range c.Links {
			links = append(links, apiConcertLink{Source: string(l.Source), URL: l.URL})
		}
		items = append(items, apiConcert{ArtistID: c.Artist, Artist: c.Name, Title: c.Title, Date: c.Date, Time: c.Time,
			Venue: c.Venue.Name, City: c.Venue.City, Country: c.Venue.Country, Distance: row.Km, Status: string(c.Status),
			Watched: c.Watched, Heard: c.Heard, Links: links})
	}
	list, ok := pageOf(w, r, items)
	if !ok {
		return
	}
	out := apiConcerts{apiList: list, On: found.On, Searching: found.Searching, Ran: found.Ran, Asked: found.Asked, Tickets: found.Tickets,
		Artists: found.Artists, Radius: concertsData{Overview: found}.Within(), Unplaced: found.Unplaced, Troubles: []apiTrouble{}}
	for _, t := range found.Troubles {
		out.Troubles = append(out.Troubles, apiTrouble{Source: string(t.Source), Kind: string(t.Why)})
	}
	apiAnswer(w, http.StatusOK, out)
}
