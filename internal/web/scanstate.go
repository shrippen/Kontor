package web

import (
	"encoding/json"
	"net/http"

	"kontor/internal/i18n"
)

// scanState is what /stand answers: how far the scan is, for the page that
// shows its progress (A-06).
type scanState struct {
	Running bool   `json:"running"`
	Read    int    `json:"read"`
	Total   int    `json:"total"`
	Err     string `json:"err"`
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
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(scanState{Running: p.Running, Read: p.Read, Total: p.Total, Err: noteSaid(p.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))})
}

// percent is how much of total is done, for a progress bar: 300 of 941 → 31.
func percent(done, total int) int {
	if total == 0 {
		return 0
	}
	return done * 100 / total
}
