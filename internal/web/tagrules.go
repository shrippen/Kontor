package web

import (
	"errors"
	"net/http"

	"kontor/internal/services/library"
)

// The page of the tag rules (S-05): try them, then stage them for
// kontor.yaml. It changes no file of music.
const (
	tagRulesPath  = "/einstellungen/tagregeln"
	tagRulesStage = "/einstellungen/tagregeln-speichern"
	// genresRun previews the genre rules over the library.
	genresRun = "/wartung/genres"
)

type tagRulesData struct {
	rulesData // the form, as that of the path rules
	Effects   []library.TagEffect
	Genres    []library.GenreEffect
	Run       bool // the genre rules in use can be applied to the library
}

func (s *server) tagRulesPage(w http.ResponseWriter, r *http.Request) {
	form, ok := s.startRules(w, r, s.Library.TagRulesText)
	if !ok {
		return
	}
	data := tagRulesData{rulesData: form}
	// Rules that do not work have no table; trying them says why.
	var err error
	data.Effects, err = s.Library.TryTags(data.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, r, err)
		return
	}
	s.renderTagRules(w, r, data)
}

func (s *server) tryTagRules(w http.ResponseWriter, r *http.Request) {
	data, ok := rulesForm(w, r)
	if !ok {
		return
	}
	s.showTagRules(w, r, tagRulesData{rulesData: data})
}

func (s *server) stageTagRules(w http.ResponseWriter, r *http.Request) {
	s.stageTried(w, r, ruleStage{
		path:  tagRulesPath,
		stage: s.Library.StageTagRules,
		tried: func(data rulesData) { s.showTagRules(w, r, tagRulesData{rulesData: data}) },
		show:  func(data rulesData) { s.renderTagRules(w, r, tagRulesData{rulesData: data}) },
	})
}

// renderTagRules adds the genres of the library to the page. Rules that do not
// work have no list of them.
func (s *server) renderTagRules(w http.ResponseWriter, r *http.Request, data tagRulesData) {
	genres, err := s.Library.TryGenres(data.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, r, err)
		return
	}
	data.Genres, data.Run = genres, s.Library.HasGenreRules() && s.AlbumCare.CanBack()
	s.renderAs(w, r, data.status(), "tagregeln", "tagrules.title", data)
}

func (s *server) askGenres(w http.ResponseWriter, r *http.Request) {
	s.toMany(w, r, s.AlbumCare.AskGenres())
}

// showTagRules shows what the rules of the form would meet.
func (s *server) showTagRules(w http.ResponseWriter, r *http.Request, data tagRulesData) {
	effects, err := s.Library.TryTags(data.Text)
	if !s.tried(w, r, &data.rulesData, err) {
		return
	}
	data.Effects = effects
	s.renderTagRules(w, r, data)
}
