package web

import (
	"errors"
	"net/http"

	"kontor/internal/services/library"
)

// The page of the names of artists: try the rules, then write them into
// kontor.yaml. It changes no file of music.
const (
	artistRulesPath = "/wartung/kuenstlernamen"
	artistRulesSave = "/wartung/kuenstlernamen-speichern"
)

type artistRulesData struct {
	rulesData // the form, as that of the path rules
	Effects   []library.ArtistEffect
	More      int // of Effects, not listed
}

// listed keeps the first rows of what the rules meet.
func (d *artistRulesData) listed(effects []library.ArtistEffect) {
	d.Effects = effects[:min(len(effects), upkeepRows)]
	d.More = len(effects) - len(d.Effects)
}

func (s *server) artistRulesPage(w http.ResponseWriter, r *http.Request) {
	text, err := s.library.ArtistRulesText()
	if err != nil {
		s.fail(w, err)
		return
	}
	data := artistRulesData{rulesData: rulesData{Text: text.Text, Stamp: text.Stamp, Waits: text.Waits, Unread: text.Unread}}
	// Rules that do not work have no table; trying them says why.
	effects, err := s.library.TryArtists(text.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, err)
		return
	}
	data.listed(effects)
	s.render(w, r, "namen", "artists.title", data)
}

func (s *server) tryArtistRules(w http.ResponseWriter, r *http.Request) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	s.showArtistRules(w, r, artistRulesData{rulesData: data})
}

// saveArtistRules writes rules that were tried; others are tried first.
func (s *server) saveArtistRules(w http.ResponseWriter, r *http.Request) {
	form, ok := rulesForm(w, r)
	if !ok {
		return
	}
	data := artistRulesData{rulesData: form}
	if data.Text != data.Tried {
		data.Edited = true
		s.showArtistRules(w, r, data)
		return
	}
	err := s.library.SaveArtistRules(data.Text, data.Stamp)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
	case errors.Is(err, library.ErrOutdated):
		data.Stale = true
	case err != nil:
		s.fail(w, err)
		return
	default:
		http.Redirect(w, r, artistRulesPath, http.StatusSeeOther)
		return
	}
	s.render(w, r, "namen", "artists.title", data)
}

// showArtistRules shows which artists the rules of the form would meet.
func (s *server) showArtistRules(w http.ResponseWriter, r *http.Request, data artistRulesData) {
	effects, err := s.library.TryArtists(data.Text)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
	case err != nil:
		s.fail(w, err)
		return
	default:
		data.Done = true
		data.listed(effects)
	}
	s.render(w, r, "namen", "artists.title", data)
}
