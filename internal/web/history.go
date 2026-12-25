package web

import (
	"math"
	"net/http"
	"strconv"

	"kontor/internal/services/history"
)

// historyPath is the address of the list of changes.
const historyPath = "/verlauf"

// historyData is the list of changes: one page of it.
type historyData struct {
	Entries []history.Entry
	Page    int
	More    bool // older changes follow
}

// changeData is the page of one change; Confirm is the action it asks about,
// or none.
type changeData struct {
	history.Entry
	Confirm history.Action
	Back    backData // the run it was made in
	Newer   int64    // the change that had better go back first, or 0
}

// historyPage lists the changes, newest first (A-02).
func (s *server) historyPage(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.URL.Query().Get("seite"))
	if err != nil || page < 1 || page > math.MaxInt32 {
		page = 1
	}
	entries, more, err := s.history.Page(page)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "verlauf", "nav.history", historyData{Entries: entries, Page: page, More: more})
}

func (s *server) changePage(w http.ResponseWriter, r *http.Request) {
	s.showChange(w, r, history.ActionNone)
}

func (s *server) showChange(w http.ResponseWriter, r *http.Request, confirm history.Action) {
	id, ok := changeID(w, r)
	if !ok {
		return
	}
	entry, err := s.history.Entry(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if confirm != history.ActionNone && entry.Action != confirm {
		http.Error(w, history.ErrNotNow.Error(), http.StatusConflict)
		return
	}
	back, err := s.backOf(entry.Library, entry.Run)
	if err != nil {
		s.fail(w, err)
		return
	}
	data := changeData{Entry: entry, Confirm: confirm, Back: back}
	if confirm == history.ActionUndo {
		if data.Newer, err = s.history.Newer(entry); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.render(w, r, "aenderung", "nav.history", data)
}

func (s *server) undo(w http.ResponseWriter, r *http.Request) {
	s.askChange(w, r, history.ActionUndo, s.history.AskUndo)
}

// retry goes on taking back a stuck change.
func (s *server) retry(w http.ResponseWriter, r *http.Request) {
	s.askChange(w, r, history.ActionRetry, s.history.AskRetry)
}

// askChange shows the page that asks about the action; only its form, sent
// with confirm, queues it.
func (s *server) askChange(w http.ResponseWriter, r *http.Request, action history.Action, ask func(int64) error) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if r.PostFormValue("confirm") != confirmed {
		s.showChange(w, r, action)
		return
	}
	id, ok := changeID(w, r)
	if !ok {
		return
	}
	if err := ask(id); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, historyPath+"/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// changeID reads the number in the address; anything else is no change.
func changeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
