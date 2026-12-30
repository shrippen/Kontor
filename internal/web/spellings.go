package web

import (
	"errors"
	"net/http"

	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
)

// The page that merges spellings of artists and genres (T-04). The preview
// and the writing are those of many albums (many.go).
const (
	spellingsPath = "/wartung/schreibweisen"
	kindParam     = "art"
	spelledField  = "name"    // a spelling of the group
	validField    = "gueltig" // the one that shall stay
	otherName     = "andere"  // or this one
	apartField    = "getrennt"
	rejoinField   = "zeigen"       // put a group kept apart back
	hiddenKey     = "ausgeblendet" // list those kept apart
)

// spellingRows is how many groups a page lists.
const spellingRows = 20

type spellingsData struct {
	Kind    model.NameKind
	Kinds   []look
	Groups  []albumcare.Group
	Reading bool // the albums are still read
	Can     bool
	Same    bool
	Total   int
	Apart   [][]string // the groups kept apart
	Hidden  bool       // the page lists those
	Parts   int
	Back    string
	More    string
}

func (s *server) spellingsPage(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	kind := kindOf(params.Get(kindParam))
	data := spellingsData{Kind: kind, Can: s.AlbumCare.CanBack(), Same: params.Has(sameKey)}
	for _, one := range []model.NameKind{model.NameArtist, model.NameGenre} {
		data.Kinds = append(data.Kinds, look{Text: "spell." + string(one), Link: spellingsPath + "?" + kindParam + "=" + string(one), On: one == kind})
	}

	data.Hidden = params.Has(hiddenKey)
	var err error
	if data.Apart, err = s.AlbumCare.Apart(kind); err != nil {
		s.fail(w, r, err)
		return
	}
	found, err := s.AlbumCare.Spellings()
	data.Reading = errors.Is(err, library.ErrCounting)
	if err != nil && !data.Reading {
		s.fail(w, r, err)
		return
	}
	groups := found.Of(kind)
	params.Del(sameKey) // told once
	rows, part := cutList(groups, spellingRows, pageAddress(params, pageField, ""))
	data.Groups, data.Total, data.Parts, data.Back, data.More = rows, len(groups), part.Parts, part.Back, part.More
	s.render(w, r, "schreibweisen", "spell.title", data)
}

// kindOf reads the kind of names; artists unless genres are asked for.
func kindOf(text string) model.NameKind {
	if model.NameKind(text) == model.NameGenre {
		return model.NameGenre
	}
	return model.NameArtist
}

// merge previews one spelling for a group, or keeps its names apart.
func (s *server) merge(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	kind, names := kindOf(r.PostForm.Get(kindParam)), r.PostForm[spelledField]
	back := spellingsPath + "?" + kindParam + "=" + string(kind)
	if r.PostForm.Has(rejoinField) {
		if err := s.AlbumCare.Rejoin(kind, names); err != nil {
			s.fail(w, r, err)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if r.PostForm.Has(apartField) {
		if err := s.AlbumCare.KeepApart(kind, names); err != nil {
			s.fail(w, r, err)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}

	to := r.PostForm.Get(otherName)
	if to == "" {
		to = r.PostForm.Get(validField)
	}
	err := s.AlbumCare.AskMerge(kind, names, to)
	if errors.Is(err, library.ErrSame) {
		http.Redirect(w, r, back+"&"+sameKey, http.StatusSeeOther)
		return
	}
	s.toMany(w, r, err)
}
