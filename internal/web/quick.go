package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
)

// The search from anywhere (#289): a page of its own without script, and the
// hits alone for the box that quick.js opens with Ctrl+K.
const (
	quickPath  = "/suche"
	quickText  = "q"
	quickPart  = "teil" // set: the hits alone, as options of the box
	quickCount = 5      // hits of each group
)

// quickLink is a page or an action of the search, by the key of its name. An
// action only leads to the page that shows what it would do.
type quickLink struct{ key, link string }

// quickPages are the points of the menu besides the books and the pages of
// maintenance and news.
var quickPages = []quickLink{
	{string(menuShelf), "/"}, {string(menuMusic), "/bibliothek"}, {string(menuInbox), "/eingang"},
	{string(menuNews), newsPath}, {string(menuUpkeep), "/wartung"}, {string(menuHistory), historyPath},
	{"stats.title", "/auswertung"}, {"watch.watched", watchedPath}, {"watch.announced", soonPath}, {"fetch.title", fetchPath},
	{"folders.title", foldersPath}, {"rules.title", rulesPath}, {"tagrules.title", tagRulesPath}, {"artists.title", artistRulesPath},
	{"spell.title", spellingsPath}, {"trash.title", trashPath}, {"health.title", healthPage}, {"diagnosis.title", diagnosisPage},
	{"revised.title", revisedPath}, {"doubles.title", doublesPath}, {"loud.title", loudPath}, {"lyrics.plain.title", plainPath},
	{"api.title", tokensPath},
}

var quickActions = []quickLink{
	{"quick.do.store", "/eingang"}, {"quick.do.undo", historyPath}, {"quick.do.restore", trashPath},
	{"quick.do.move", rulesPath}, {"quick.do.tags", wallPath + "?" + pickParam + "=1"},
	{"quick.do.genres", tagRulesPath}, {"quick.do.spellings", spellingsPath}, {"quick.do.doubles", doublesPath},
	{"quick.do.loud", loudPath}, {"quick.do.lyrics", plainPath}, {"quick.do.watch", watchedPath},
}

type quickHit struct{ Name, Sub, Link string }

type quickGroup struct {
	Key  string // of its name
	Hits []quickHit
}

type quickData struct {
	Query  string
	Box    bool // the hits are options of the box, not links of the page
	Count  int
	Groups []quickGroup // those with hits
}

func (s *server) quickPage(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	lang := i18n.Pick(r.Header.Get("Accept-Language"))
	data := quickData{Query: strings.TrimSpace(params.Get(quickText)), Box: params.Has(quickPart)}
	if err := s.quickFind(lang, &data); err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !data.Box {
		s.render(w, r, "suche", "quick.title", data)
		return
	}

	var out strings.Builder
	if err := s.pages["suche"].ExecuteTemplate(&out, "hits", view{Lang: lang, Data: data}); err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, out.String())
}

// quickFind fills in the groups that have a hit for the text of data.
func (s *server) quickFind(lang i18n.Lang, data *quickData) error {
	if data.Query == "" {
		return nil
	}
	music, err := s.library.Quick(data.Query, quickCount)
	if err != nil {
		return err
	}
	shelved, err := s.books.Quick(data.Query, quickCount)
	if err != nil {
		return err
	}

	var albums, artists, novels []quickHit
	for _, c := range music.Albums {
		albums = append(albums, quickHit{Name: folderOr(c.Title, c.Folder), Sub: c.Artist, Link: albumPath(c.Folder)})
	}
	for _, a := range music.Artists {
		link := wallPath + "?" + url.Values{quickText: {a.Name}}.Encode()
		if a.ID != "" {
			link = artistsPath + "/" + url.PathEscape(a.ID)
		}
		artists = append(artists, quickHit{Name: a.Name, Link: link})
	}
	for _, b := range shelved {
		novels = append(novels, quickHit{Name: folderOr(b.Title, b.Folder), Sub: strings.Join(b.Authors, ", "), Link: bookPath(b.Library, b.Folder)})
	}

	for _, group := range []quickGroup{
		{"quick.pages", matching(lang, data.Query, s.quickPagesNow())},
		{"quick.albums", albums}, {"quick.artists", artists}, {"quick.books", novels},
		{"quick.actions", matching(lang, data.Query, quickActions)},
	} {
		if len(group.Hits) > 0 {
			data.Groups = append(data.Groups, group)
			data.Count += len(group.Hits)
		}
	}
	return nil
}

// quickPagesNow adds the pages of the audiobooks, if there are any.
func (s *server) quickPagesNow() []quickLink {
	shelves := s.books.Names()
	if len(shelves) == 0 {
		return quickPages
	}
	out := append([]quickLink{{string(menuBooks), shelfPath(shelves[0])}}, quickPages...)
	return append(out, quickLink{"originals.title", originalsPath})
}

// matching are the links whose name in this language holds the text, those that
// begin with it first.
func matching(lang i18n.Lang, text string, links []quickLink) []quickHit {
	lower := strings.ToLower(text)
	var found []quickHit
	for _, l := range links {
		if name := i18n.T(lang, l.key); strings.Contains(strings.ToLower(name), lower) {
			found = append(found, quickHit{Name: name, Link: l.link})
		}
	}
	return model.StartsFirst(found, quickCount, func(h quickHit) bool { return strings.HasPrefix(strings.ToLower(h.Name), lower) })
}

// folderOr is the title of an album or book, or its folder if the tags give none.
func folderOr(title, folder string) string {
	if title == "" {
		return folder
	}
	return title
}
