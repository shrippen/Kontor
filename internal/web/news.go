package web

import (
	"net/http"
	"net/url"
	"slices"

	"kontor/internal/model"
)

// The four views of the news, each a tab with its own address: what came out,
// what is announced (B-03), who is watched, and the downloads.
const (
	newsPath    = "/neues"
	soonPath    = newsPath + "/angekuendigt"
	watchedPath = newsPath + "/beobachtet"
	getPath     = newsPath + "/holen"

	// newsShown is how many releases a page of a view lists.
	newsShown = 200

	// soonView names the announced in the field of a form, see newsView.
	soonView = "angekuendigt"
)

// newsTab is a tab over the news. Count is of what is new, 0 for none.
type newsTab struct {
	Text, Link string
	Count      int
	On         bool
}

// NewsTabs are the tabs; the page of one artist lies under the watched.
func (v view) NewsTabs() []newsTab {
	on := func(pages ...string) bool { return slices.Contains(pages, v.Page) }
	return []newsTab{
		{"watch.new", newsPath, v.Menu.News.All, on("neues")},
		{"watch.announced", soonPath, 0, on("angekuendigt")},
		{"watch.watched", watchedPath, 0, on("beobachtet", "diskografie")},
		{"fetch.title", getPath, 0, on("nachschub")},
	}
}

// newsData is a list of releases.
type newsData struct {
	View     string // for the forms, see newsView
	Rows     []model.News
	Listed   cut    // which releases these are
	At       string // the page, for the way back from a form
	CanFetch bool
	Watched  int
	Unsure   int // of them, whose releases are not surely all known
	Undated  undated
	Maybe    int // announced releases that may be out by now
}

// undated are the releases without a date, with the way to them: the first
// artists by name, the rest only counted.
type undated struct {
	Albums int
	By     []model.Watched
	More   int
}

func shownNews(all []model.News, asked url.Values) newsData {
	rows, listed := cutList(all, newsShown, pageAddress(asked, pageField, ""))
	return newsData{Rows: rows, Listed: listed, At: onPage("?", listed.Page)}
}

func (s *server) newsPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Artists.Overview()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := shownNews(found.Fresh, r.URL.Query())
	data.View, data.CanFetch, data.Watched, data.Unsure = "neu", found.CanFetch, len(found.Watched), found.Unsure
	data.Maybe = found.Maybe
	by := found.Undated.By
	named := min(len(by), namesShown)
	data.Undated = undated{Albums: len(found.Undated.Groups), By: by[:named], More: len(by) - named}
	s.render(w, r, "neues", "watch.new", data)
}

// soonPage lists the announced; nothing can be fetched before its day.
func (s *server) soonPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Artists.Overview()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := shownNews(found.Announced, r.URL.Query())
	data.View, data.Watched, data.Unsure = soonView, len(found.Watched), found.Unsure
	s.render(w, r, "angekuendigt", "watch.announced", data)
}

// newsView is the address of the view a form names; what is not one is the
// first.
func newsView(name string) string {
	if name == soonView {
		return soonPath
	}
	return newsPath
}

// oldArtists leads the address all of this had on to what it was opened for:
// a search or a page of suggestions, else what is new.
func oldArtists(w http.ResponseWriter, r *http.Request) {
	to := newsPath
	if r.URL.RawQuery != "" {
		to = watchedPath + "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, to, http.StatusFound)
}
