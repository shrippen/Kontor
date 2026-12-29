package web

import (
	"net/http"
	"net/url"
	"time"

	"kontor/internal/services/books"
	"kontor/internal/services/volumes"
)

// volumesOf is what is known of the series shown, and whether some are asked.
func (s *server) volumesOf(library string, groups []books.Group) (map[string]volumes.State, bool, error) {
	var names []string
	for _, group := range groups {
		if group.Series != "" {
			names = append(names, group.Series)
		}
	}
	found, err := s.Volumes.Of(library, names, time.Now())
	if err != nil {
		return nil, false, err
	}
	for _, state := range found {
		if state.Waiting {
			return found, true, nil
		}
	}
	return found, false, nil
}

// askVolumes asks Audible about one series, or without one about all, and
// goes back to the book or the list it was asked from.
func (s *server) askVolumes(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	name, series := r.PathValue("library"), r.PostFormValue("reihe")
	// Only the query of a list: the redirect stays on the shelf.
	query, err := url.ParseQuery(r.PostFormValue("zurueck"))
	if err != nil {
		query = url.Values{}
	}
	if series == "" {
		query.Set(lookParam, bySeries)
	}
	back := shelfPath(name) + "?" + query.Encode()
	if folder := r.PostFormValue("buch"); folder != "" {
		back = bookPath(name, folder)
	}

	if series == "" {
		s.goOn(w, r, back, s.Volumes.AskAll(name))
		return
	}
	s.goOn(w, r, back, s.Volumes.Ask(name, series))
}
