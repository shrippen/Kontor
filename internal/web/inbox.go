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

// store queues the import of one folder as the chosen release (E-02, E-03)
// and shows the page again. Nothing waits for disk or network: the
// background run imports.
func (s *server) store(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if err := s.inbox.Ask(r.PostFormValue("folder"), r.PostFormValue("release")); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}
