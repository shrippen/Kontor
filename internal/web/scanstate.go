package web

import (
	"encoding/json"
	"net/http"
)

// scanState is what /stand answers: how far the scan is, for the page that
// shows its progress (A-06).
type scanState struct {
	Running bool   `json:"running"`
	Read    int    `json:"read"`
	Total   int    `json:"total"`
	Err     string `json:"err"`
	// Activity is all Kontor does, for the sign in the header; only /stand
	// tells it.
	Activity *load `json:"activity,omitempty"`
}

// statePath is where the page asks; ?bibliothek= names one of the audiobooks.
const (
	statePath  = "/stand"
	stateShelf = "bibliothek"
)

func (s *server) scanState(w http.ResponseWriter, r *http.Request) {
	p := s.library.Progress()
	if name := r.URL.Query().Get(stateShelf); name != "" {
		var err error
		if p, err = s.bookScan(name); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	lang := langOf(r)
	now := s.doing().load(lang)
	answerState(w, scanState{Running: p.Running, Read: p.Read, Total: p.Total, Err: noteSaid(p.Err).in(lang), Activity: &now})
}

// answerState answers how far a run is, never from a cache.
func answerState(w http.ResponseWriter, state scanState) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(state)
}

// percent is how much of total is done, for a progress bar: 300 of 941 → 31.
func percent(done, total int) int {
	if total == 0 {
		return 0
	}
	return done * 100 / total
}
