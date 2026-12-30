package web

import (
	"net/http"
	"time"
)

// What the page "Entdecken" shows (#382). It reads the database alone and
// starts no search.

type apiDiscoverState struct {
	On        bool         `json:"on"`
	Searching bool         `json:"searching"`
	Ran       bool         `json:"ran"`
	Asked     time.Time    `json:"asked,omitzero"`
	NoIDs     bool         `json:"no_artist_ids"`
	NotAsked  int          `json:"artists_not_asked"`
	Fewer     int          `json:"albums_not_listed"`
	Troubles  []apiTrouble `json:"troubles"`
}

type apiTrouble struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
}

type apiSimilarArtist struct {
	ID      string   `json:"artist_id"`
	Name    string   `json:"name"`
	Because []string `json:"because"`
	URL     string   `json:"url"`
}

type apiMissingAlbum struct {
	Group    string `json:"release_group_id"`
	Title    string `json:"title"`
	Date     string `json:"date"`
	ArtistID string `json:"artist_id"`
	Artist   string `json:"artist"`
	Rest     int    `json:"more_of_artist"`
	Download string `json:"download"`
	URL      string `json:"url"`
}

// Where MusicBrainz shows an artist and a release group.
const (
	artistPages = "https://musicbrainz.org/artist/"
	groupPages  = "https://musicbrainz.org/release-group/"
)

func (s *server) apiDiscover(w http.ResponseWriter, _ *http.Request) {
	found, err := s.Finds.Overview()
	if err != nil {
		apiFail(w, err)
		return
	}
	out := apiDiscoverState{On: found.On, Searching: found.Searching, Ran: found.Ran, Asked: found.Asked, NoIDs: found.NoIDs,
		NotAsked: found.NotAsked, Fewer: found.Fewer, Troubles: []apiTrouble{}}
	for _, t := range found.Troubles {
		out.Troubles = append(out.Troubles, apiTrouble{Source: string(t.Source), Kind: string(t.Why)})
	}
	apiAnswer(w, http.StatusOK, out)
}

// apiSimilar lists the artists the collection lacks, the best first.
func (s *server) apiSimilar(w http.ResponseWriter, r *http.Request) {
	found, err := s.Finds.Overview()
	if err != nil {
		apiFail(w, err)
		return
	}
	var out []apiSimilarArtist
	for _, f := range found.Artists {
		url := ""
		if f.Artist.ID != "" {
			url = artistPages + f.Artist.ID
		}
		out = append(out, apiSimilarArtist{ID: f.Artist.ID, Name: f.Artist.Name, Because: append([]string{}, f.Because...), URL: url})
	}
	apiPage(w, r, out)
}

// apiMissing lists the studio albums lacking of the collection's artists.
func (s *server) apiMissing(w http.ResponseWriter, r *http.Request) {
	found, err := s.Finds.Overview()
	if err != nil {
		apiFail(w, err)
		return
	}
	var out []apiMissingAlbum
	for _, a := range found.Albums {
		out = append(out, apiMissingAlbum{Group: a.Group.ID, Title: a.Group.Title, Date: a.Group.FirstDate, ArtistID: a.ArtistID,
			Artist: a.Artist, Rest: a.Rest, Download: string(a.Got), URL: groupPages + a.Group.ID})
	}
	apiPage(w, r, out)
}
