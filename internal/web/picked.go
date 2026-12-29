package web

import (
	"net/http"
	"net/url"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// Picking many albums on the wall (L-07). Each album has a button of its own
// that is kept at once: no tick can be lost by a filter or another page.
//
//	/bibliothek?auswahl=1 ─► POST /auswahl?<filters> ─► /bibliothek?<filters>#a-3
const (
	pickPath  = "/auswahl"
	pickParam = "auswahl" // the wall shows the buttons
	onlyParam = "nur"     // the wall shows the picked albums alone
	howField  = "wie"     // one album, "album"
	allField  = "alle"    // every album of the filters
	noneField = "leeren"
	spotField = "stelle" // where on the page to come back to

	markPick = "dazu"
	markDrop = "weg"
)

// pickedCard is a card of the wall with whether it is picked.
type pickedCard struct {
	model.Card
	Picked bool
	Spot   string // its anchor
}

// wallPick is what the wall knows of the pick.
type wallPick struct {
	Picking bool   // the buttons show
	Only    bool   // only the picked albums are listed
	Count   int    // picked, over all pages and filters
	Action  string // address of its forms, with the filters of the wall
	Start   string // address that shows the buttons, or hides them
	OnlyAt  string // address that lists the picked alone, or all again
	Loud    bool   // loudness can be recomputed now
}

// wallQuery reads the filters of the wall from its address.
func wallQuery(params url.Values) library.Query {
	decade, _ := strconv.Atoi(params.Get("jahrzehnt"))
	return library.Query{Text: params.Get("q"), Decade: decade, Quality: model.Quality(params.Get("qualitaet")),
		Words: model.Words(params.Get("texte")), Order: library.Order(params.Get("sortierung"))}
}

// found lists the albums the wall of this address shows, over all pages.
func found(cards []model.Card, params url.Values, picked map[string]bool) []model.Card {
	out := library.Find(cards, wallQuery(params))
	if !params.Has(onlyParam) {
		return out
	}
	kept := out[:0]
	for _, c := range out {
		if picked[c.Folder] {
			kept = append(kept, c)
		}
	}
	return kept
}

func (s *server) pickedSet() (map[string]bool, error) {
	folders, err := s.library.Picked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(folders))
	for _, folder := range folders {
		out[folder] = true
	}
	return out, nil
}

// wallPickOf is what the wall shows about the pick of this address.
func wallPickOf(params url.Values, picked map[string]bool) wallPick {
	flip := func(key string) string {
		value := "1"
		if params.Has(key) {
			value = ""
		}
		return with(without(params, pageField), key, value)
	}
	return wallPick{Picking: params.Has(pickParam), Only: params.Has(onlyParam), Count: len(picked),
		Action: pickPath + "?" + params.Encode(), Start: flip(pickParam), OnlyAt: flip(onlyParam)}
}

// marked puts the pick on the cards of a page.
func marked(cards []model.Card, picked map[string]bool) []pickedCard {
	out := make([]pickedCard, len(cards))
	for i, c := range cards {
		out[i] = pickedCard{Card: c, Picked: picked[c.Folder], Spot: "a-" + strconv.Itoa(i)}
	}
	return out
}

// pickAlbums keeps what a button of the wall says.
func (s *server) pickAlbums(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	params := r.URL.Query()
	if err := s.keepPick(r.PostForm, params); err != nil {
		s.fail(w, r, err)
		return
	}

	to := "/bibliothek?" + params.Encode()
	if spot := r.PostForm.Get(spotField); spot != "" {
		to += "#" + url.PathEscape(spot)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *server) keepPick(form, params url.Values) error {
	if form.Has(noneField) {
		return s.library.DropPicked()
	}

	folders, how := form["album"], form.Get(howField)
	if form.Has(allField) {
		cards, err := s.library.Cards()
		if err != nil {
			return err
		}
		picked, err := s.pickedSet()
		if err != nil {
			return err
		}
		how, folders = form.Get(allField), nil
		for _, c := range found(cards, params, picked) {
			folders = append(folders, c.Folder)
		}
	}

	mark := library.PickAlbums
	if how == markDrop {
		mark = library.DropAlbums
	}
	return s.library.Pick(folders, mark)
}
