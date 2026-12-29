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
	form, ok := s.startRules(w, r, s.library.ArtistRulesText)
	if !ok {
		return
	}
	data := artistRulesData{rulesData: form}
	// Rules that do not work have no table; trying them says why.
	effects, err := s.library.TryArtists(data.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, r, err)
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

func (s *server) saveArtistRules(w http.ResponseWriter, r *http.Request) {
	s.saveTried(w, r, ruleSave{
		path:  artistRulesPath,
		save:  s.library.SaveArtistRules,
		tried: func(data rulesData) { s.showArtistRules(w, r, artistRulesData{rulesData: data}) },
		show: func(data rulesData) {
			s.render(w, r, "namen", "artists.title", artistRulesData{rulesData: data})
		},
	})
}

// showArtistRules shows which artists the rules of the form would meet.
func (s *server) showArtistRules(w http.ResponseWriter, r *http.Request, data artistRulesData) {
	effects, err := s.library.TryArtists(data.Text)
	if !s.tried(w, r, &data.rulesData, err) {
		return
	}
	data.listed(effects)
	s.render(w, r, "namen", "artists.title", data)
}
