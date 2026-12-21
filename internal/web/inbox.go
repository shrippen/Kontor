package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/services/inbox"
)

// inboxView is the inbox page's data: the folders, and what the last
// request for many of them did (the query of the redirect; "" before).
type inboxView struct {
	Results []inbox.Result
	Asked   bool
	Taken   int
	Skipped int
	Pick    bool // some folder can be picked
}

// inboxPage lists the folders in auto, preview and bootleg with the releases the
// background search found (E-06, E-07). It reads only what is stored.
func (s *server) inboxPage(w http.ResponseWriter, r *http.Request) {
	results, err := s.inbox.Results()
	if err != nil {
		s.fail(w, err)
		return
	}
	view := inboxView{Results: results}
	for _, res := range results {
		view.Pick = view.Pick || res.Askable
	}
	q := r.URL.Query()
	taken, errTaken := strconv.Atoi(q.Get(takenKey))
	skipped, errSkipped := strconv.Atoi(q.Get(skippedKey))
	if errTaken == nil && errSkipped == nil && taken >= 0 && skipped >= 0 {
		view.Asked, view.Taken, view.Skipped = true, taken, skipped
	}
	s.render(w, r, "eingang", "nav.inbox", view)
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

// takenKey and skippedKey carry the count of a request for many folders
// back to the page.
const (
	takenKey   = "angenommen"
	skippedKey = "uebersprungen"
)

// previewAll queues the preview of the chosen folders as their best
// releases (E-11) and shows the page with how many were taken.
func (s *server) previewAll(w http.ResponseWriter, r *http.Request) {
	s.askAll(w, r, s.inbox.AskPreviews)
}

// storeAll queues the import of the chosen folders' newest previews
// (E-11) and shows the page with how many were taken.
func (s *server) storeAll(w http.ResponseWriter, r *http.Request) {
	s.askAll(w, r, s.inbox.AskStores)
}

func (s *server) askAll(w http.ResponseWriter, r *http.Request, ask func([]string) (int, int, error)) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	folders := r.PostForm["folder"]
	if len(folders) == 0 {
		http.Error(w, errNoChoice.Error(), http.StatusBadRequest)
		return
	}
	taken, skipped, err := ask(folders)
	if err != nil {
		s.fail(w, err)
		return
	}
	query := url.Values{takenKey: {strconv.Itoa(taken)}, skippedKey: {strconv.Itoa(skipped)}}
	http.Redirect(w, r, "/eingang?"+query.Encode(), http.StatusSeeOther)
}

var errNoChoice = errors.New("no folder chosen")
