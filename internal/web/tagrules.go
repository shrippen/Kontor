package web

import (
	"errors"
	"net/http"

	"kontor/internal/services/library"
)

// The page of the tag rules (S-05): try them, then write them into
// kontor.yaml. It changes no file of music.
const (
	tagRulesPath = "/wartung/tagregeln"
	tagRulesSave = "/wartung/tagregeln-speichern"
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
	text, err := s.library.TagRulesText()
	if err != nil {
		s.fail(w, err)
		return
	}
	data := tagRulesData{rulesData: rulesData{Text: text.Text, Stamp: text.Stamp, Waits: text.Waits, Unread: text.Unread}}
	// Rules that do not work have no table; trying them says why.
	data.Effects, err = s.library.TryTags(text.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, err)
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

// saveTagRules writes rules that were tried; others are tried first.
func (s *server) saveTagRules(w http.ResponseWriter, r *http.Request) {
	form, ok := rulesForm(w, r)
	if !ok {
		return
	}
	data := tagRulesData{rulesData: form}
	if data.Text != data.Tried {
		data.Edited = true
		s.showTagRules(w, r, data)
		return
	}
	err := s.library.SaveTagRules(data.Text, data.Stamp)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
	case errors.Is(err, library.ErrOutdated):
		data.Stale = true
	case err != nil:
		s.fail(w, err)
		return
	default:
		http.Redirect(w, r, tagRulesPath, http.StatusSeeOther)
		return
	}
	s.renderTagRules(w, r, data)
}

// renderTagRules adds the genres of the library to the page. Rules that do not
// work have no list of them.
func (s *server) renderTagRules(w http.ResponseWriter, r *http.Request, data tagRulesData) {
	genres, err := s.library.TryGenres(data.Text)
	if err != nil && !errors.Is(err, library.ErrRules) {
		s.fail(w, err)
		return
	}
	data.Genres, data.Run = genres, s.library.HasGenreRules() && s.library.CanBack()
	s.render(w, r, "tagregeln", "tagrules.title", data)
}

func (s *server) askGenres(w http.ResponseWriter, r *http.Request) {
	s.toMany(w, r, s.library.AskGenres())
}

// showTagRules shows what the rules of the form would meet.
func (s *server) showTagRules(w http.ResponseWriter, r *http.Request, data tagRulesData) {
	effects, err := s.library.TryTags(data.Text)
	switch {
	case errors.Is(err, library.ErrRules):
		data.Wrong = whyWrong(err)
	case err != nil:
		s.fail(w, err)
		return
	default:
		data.Done, data.Effects = true, effects
	}
	s.renderTagRules(w, r, data)
}
