package web

import (
	"net/http"
	"strconv"
	"strings"
)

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

// preview queues the plan of one folder as the chosen release, or the one
// named in the text field (E-02, E-07), and shows the page again. Nothing
// waits for disk or network: the background run plans.
func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	release := r.PostFormValue("other")
	if strings.TrimSpace(release) == "" {
		release = r.PostFormValue("release")
	}
	if err := s.inbox.AskPreview(r.PostFormValue("folder"), release); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}

// store queues the import of the plan the page showed (E-02, E-03) and
// shows the page again; the background run imports.
func (s *server) store(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	id, err := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.inbox.AskStore(r.PostFormValue("folder"), id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}
