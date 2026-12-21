package web

import "net/http"

// inboxPage lists the folders in auto, preview and bootleg with the releases the
// background search found (E-06, E-07). It reads only what is stored.
func (s *server) inboxPage(w http.ResponseWriter, r *http.Request) {
	results, err := s.inbox.Results()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "eingang", "nav.inbox", results)
}
