package web

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
	"kontor/internal/services/watch"
)

// The search from anywhere (#289): a page of its own without script, and the
// hits alone for the box that quick.js opens with Ctrl+K.
const (
	quickPath  = "/suche"
	quickText  = "q"
	quickPart  = "teil" // set: the hits alone, as options of the box
	quickCount = 5      // hits of each group
)

// quickLink is a page or an action of the search, by the key of its name and,
// for a page of one library of audiobooks, of that. An action only leads to the
// page that shows what it would do.
type quickLink struct{ key, link, library string }

// quickPages are the points of the menu besides the books and the pages of
// maintenance and news.
var quickPages = []quickLink{
	{key: string(menuShelf), link: "/"}, {key: string(menuMusic), link: "/bibliothek"}, {key: string(menuInbox), link: "/eingang"},
	{key: string(menuNews), link: newsPath}, {key: string(menuFinds), link: discoverPath}, {key: string(menuConcerts), link: concertsPath},
	{key: string(menuUpkeep), link: "/wartung"}, {key: string(menuHistory), link: historyPath},
	{key: "stats.title", link: "/auswertung"}, {key: "watch.watched", link: watchedPath}, {key: "watch.announced", link: soonPath}, {key: "fetch.title", link: fetchPath},
	{key: "folders.title", link: foldersPath}, {key: "rules.title", link: rulesPath}, {key: "tagrules.title", link: tagRulesPath}, {key: "artists.title", link: artistRulesPath},
	{key: "spell.title", link: spellingsPath}, {key: "trash.title", link: trashPath}, {key: "health.title", link: healthPage}, {key: "diagnosis.title", link: diagnosisPage},
	{key: "revised.title", link: revisedPath}, {key: "doubles.title", link: doublesPath}, {key: "loud.title", link: loudPath}, {key: "lossy.title", link: lossyPath}, {key: "lyrics.plain.title", link: plainPath},
	{key: "api.title", link: tokensPath}, {key: "about.title", link: aboutPath},
}

var quickActions = []quickLink{
	{key: "quick.do.store", link: "/eingang"}, {key: "quick.do.undo", link: historyPath}, {key: "quick.do.restore", link: trashPath},
	{key: "quick.do.move", link: rulesPath}, {key: "quick.do.tags", link: wallPath + "?" + pickParam + "=1"},
	{key: "quick.do.genres", link: tagRulesPath}, {key: "quick.do.spellings", link: spellingsPath}, {key: "quick.do.doubles", link: doublesPath},
	{key: "quick.do.loud", link: loudPath}, {key: "quick.do.lyrics", link: plainPath}, {key: "quick.do.watch", link: watchedPath},
	{key: "ending.title", link: "/wartung?art=" + string(model.HintEnding) + "#liste"},
}

type quickHit struct{ Name, Sub, Link string }

type quickGroup struct {
	Key   string // of its name
	Hits  []quickHit
	Count int         // of all, shown or not
	Rest  []quickRest // where all of them are, if a page has them
}

// quickRest is a row that leads to all of a group: the wall of the music, or
// the shelf of a library of audiobooks, searched for the same text. Key is that
// of its words, which name the library.
type quickRest struct{ Key, Library, Link string }

type quickData struct {
	Query  string
	Box    bool         // the hits are options of the box, not links of the page
	Count  int          // hits shown
	Total  int          // of all
	Groups []quickGroup // those with hits
}

func (s *server) quickPage(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	lang := langOf(r)
	data := quickData{Query: strings.TrimSpace(params.Get(quickText)), Box: params.Has(quickPart)}
	if err := s.quickFind(lang, &data); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !data.Box {
		s.render(w, r, "suche", "quick.title", data)
		return
	}

	var out strings.Builder
	if err := s.pages["suche"].ExecuteTemplate(&out, "hits", view{Lang: lang, Data: data}); err != nil {
		s.fail(w, r, err)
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
	music, err := s.Library.Quick(data.Query, quickCount)
	if err != nil {
		return err
	}
	shelved, err := s.Books.Quick(data.Query, quickCount)
	if err != nil {
		return err
	}

	groups := []quickGroup{
		matching(lang, "quick.pages", data.Query, s.quickPagesNow()),
		albumGroup(music, data.Query),
		artistGroup(music, data.Query),
		bookGroup(shelved, data.Query),
		matching(lang, "quick.actions", data.Query, quickActions),
	}
	for _, group := range groups {
		if len(group.Hits) > 0 {
			data.Groups = append(data.Groups, group)
			data.Count += len(group.Hits)
			data.Total += group.Count
		}
	}
	return nil
}

// searched is a page with its search filled in.
func searched(path, text string) string {
	return path + "?" + url.Values{quickText: {text}}.Encode()
}

func albumGroup(music library.Hits, text string) quickGroup {
	group := quickGroup{Key: "quick.albums", Count: music.AlbumCount}
	for _, c := range music.Albums {
		group.Hits = append(group.Hits, quickHit{Name: folderOr(c.Title, c.Folder), Sub: c.Artist, Link: albumPath(c.Folder)})
	}
	if group.Count > len(group.Hits) {
		group.Rest = []quickRest{{Key: "quick.rest.albums", Link: searched(wallPath, text)}}
	}
	return group
}

// artistGroup leads to an artist's page, or to the wall where no ID names one.
func artistGroup(music library.Hits, text string) quickGroup {
	group := quickGroup{Key: "quick.artists", Count: music.ArtistCount}
	for _, a := range music.Artists {
		link := searched(wallPath, a.Name)
		if a.ID != model.VariousArtistsID && watch.ValidID(a.ID) {
			link = artistsPath + "/" + url.PathEscape(a.ID)
		}
		group.Hits = append(group.Hits, quickHit{Name: a.Name, Link: link})
	}
	if group.Count > len(group.Hits) {
		group.Rest = []quickRest{{Key: "quick.rest.artists", Link: searched(wallPath, text)}}
	}
	return group
}

func bookGroup(shelved books.Found, text string) quickGroup {
	group := quickGroup{Key: "quick.books", Count: shelved.Count}
	for _, b := range shelved.Books {
		sub := strings.Join(b.Authors, ", ")
		if len(shelved.Libraries) > 1 {
			sub = strings.TrimPrefix(sub+" · "+b.Library, " · ") // the same book may be in both
		}
		group.Hits = append(group.Hits, quickHit{Name: folderOr(b.Title, b.Folder), Sub: sub, Link: bookPath(b.Library, b.Folder)})
	}
	if group.Count <= len(group.Hits) {
		return group
	}
	for _, name := range shelved.Libraries {
		group.Rest = append(group.Rest, quickRest{Key: "quick.rest.shelf", Library: name, Link: searched(shelfPath(name), text)})
	}
	return group
}

// quickPagesNow adds the shelf and the maintenance of each library of
// audiobooks, if there are any, behind the general pages.
func (s *server) quickPagesNow() []quickLink {
	names := s.Books.Names()
	if len(names) == 0 {
		return quickPages
	}
	out := append(slices.Clone(quickPages), quickLink{key: "originals.title", link: originalsPath})
	for _, name := range names {
		out = append(out,
			quickLink{key: string(menuBooks), link: shelfPath(name), library: name},
			quickLink{key: string(menuUpkeep), link: carePath(name), library: name})
	}
	return out
}

// matching is the group of the links whose name in this language holds the text:
// one named just so first, then those that begin with it.
func matching(lang i18n.Lang, key, text string, links []quickLink) quickGroup {
	lower := strings.ToLower(text)
	var found []quickHit
	for _, l := range links {
		name := i18n.T(lang, l.key)
		if l.library != "" {
			name += " · " + l.library
		}
		if strings.Contains(strings.ToLower(name), lower) {
			found = append(found, quickHit{Name: name, Link: l.link})
		}
	}
	return quickGroup{Key: key, Count: len(found), Hits: model.Ranked(found, quickCount,
		func(h quickHit) bool { return strings.ToLower(h.Name) == lower },
		func(h quickHit) bool { return strings.HasPrefix(strings.ToLower(h.Name), lower) })}
}

// folderOr is the title of an album or book, or its folder if the tags give none.
func folderOr(title, folder string) string {
	if title == "" {
		return folder
	}
	return title
}
