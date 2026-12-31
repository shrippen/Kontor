package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
)

// The page on which the owner says which file is which track (E-08).
const (
	pairPath   = "/eingang/zuordnen"
	releaseKey = "release"
	// choiceField comes before the number of a file: "t0" is the first one's.
	choiceField = "t"
)

func (s *server) pairRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+pairPath, s.pairPage)
	mux.HandleFunc("POST "+pairPath, s.askPairing)
	mux.HandleFunc("POST "+pairPath+"/vorschau", s.pair)
	mux.HandleFunc("POST "+pairPath+"/verwerfen", s.unpair)
}

// pairingView is the page: what is read, the choice each file shows, and why
// the last one was refused.
type pairingView struct {
	inbox.PairView
	Selected []int
	Refused  string // a key of the texts, "" for none
	Writes   bool   // albums can be stored now
}

// Queue has the files as they were read, one for each row.
func (v pairingView) Queue() string {
	list := playing{Key: inboxTonePath + "?" + v.Folder, Title: v.Folder, Link: pairAt(v.Folder)}
	for _, file := range v.Inbox {
		row := model.TrackRow{Track: model.Track{Length: file.Length, Audio: model.Audio{Codec: file.Codec}}, Name: file.Name}
		track := soundOf(inboxTonePath, url.Values{folderParam: {v.Folder}}, row)
		if file.Codec == "" { // read before the codec was kept: converted to be safe
			track.Source += "&" + convertParam + "=1"
		}
		list.Tracks = append(list.Tracks, track)
	}
	return list.json()
}

// selected is the choice each file starts with: the owner's, else what
// Kontor is sure of.
func selected(p model.Pairing) []int {
	if len(p.Chosen) == len(p.Inbox) {
		return p.Chosen
	}
	out := make([]int, len(p.Inbox))
	for i, file := range p.Inbox {
		out[i] = file.Proposed
	}
	return out
}

func (s *server) pairPage(w http.ResponseWriter, r *http.Request) {
	view, err := s.Inbox.Pairing(r.URL.Query().Get(folderField))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "zuordnen", "nav.inbox", pairingView{PairView: view, Selected: selected(view.Pairing), Writes: s.Inbox.Writes()})
}

func pairAt(folder string) string {
	return pairPath + "?" + url.Values{folderField: {folder}}.Encode()
}

// askPairing has the files and the release read, the one chosen in the form
// of the preview or named there.
func (s *server) askPairing(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	release := r.PostFormValue("other")
	if strings.TrimSpace(release) == "" {
		release = r.PostFormValue(releaseKey)
	}
	folder := r.PostFormValue(folderField)
	if err := s.Inbox.AskPairing(folder, release); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, pairAt(folder), http.StatusSeeOther)
}

// refusedChoice names why a choice was not taken, "" for another error.
func refusedChoice(err error) string {
	switch {
	case errors.Is(err, inbox.ErrUnchosen):
		return "pair.unchosen"
	case errors.Is(err, prepare.ErrTwice):
		return "pair.twice"
	case errors.Is(err, prepare.ErrNoTrack):
		return "pair.nothing"
	}
	return ""
}

// pair takes the owner's choice and queues the preview with it. A choice that
// does not hold is shown again as it was sent.
func (s *server) pair(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, manyLimit) {
		return
	}
	var chosen []int
	for i := 0; r.PostForm.Has(choiceField + strconv.Itoa(i)); i++ {
		t, err := strconv.Atoi(r.PostFormValue(choiceField + strconv.Itoa(i)))
		if err != nil {
			t = model.Unchosen
		}
		chosen = append(chosen, t)
	}

	folder := r.PostFormValue(folderField)
	err := s.Inbox.Pair(folder, r.PostFormValue(releaseKey), chosen)
	if err == nil {
		http.Redirect(w, r, "/eingang", http.StatusSeeOther)
		return
	}
	why := refusedChoice(err)
	if why == "" {
		s.fail(w, r, err)
		return
	}
	view, err := s.Inbox.Pairing(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderAs(w, r, http.StatusBadRequest, "zuordnen", "nav.inbox", pairingView{PairView: view, Selected: chosen, Refused: why, Writes: s.Inbox.Writes()})
}

// unpair forgets the owner's choice.
func (s *server) unpair(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if err := s.Inbox.Unpair(r.PostFormValue(folderField)); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/eingang", http.StatusSeeOther)
}
