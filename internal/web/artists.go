package web

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/watch"
)

// The pages of the watched artists, labels and series (B-01 to B-03, B-05) and of one artist (L-06).
const (
	artistsPath = "/kuenstler"

	suggestionsPage = 50
	newsShown       = 200     // of the new and of the announced releases
	artistsLimit    = 1 << 16 // of the form that watches a page of suggestions

	idField    = "id"
	namePrefix = "name." // name.<id> is the name of an artist to watch
	kindField  = "art"
	sinceField = "ab"
	modeField  = "modus"
	wantField  = "qualitaet"
	groupField = "werk"
	listField  = "liste" // set if the button is on the page of all artists
	queryField = "suche"
	whatField  = "was" // artist, label or series
)

// kindChoices are the boxes of a profile, primary kinds first.
var kindChoices = []string{model.KindAlbum, model.KindEP, model.KindSingle,
	model.KindLive, model.KindCompilation, model.KindSoundtrack, model.KindRemix}

type newsList struct {
	Rows     []model.News
	More     int // not shown
	CanFetch bool
}

// The choices of a search and of a profile, as the page lists them.
var (
	whatChoices = []model.WatchKind{model.WatchArtist, model.WatchLabel, model.WatchSeries}
	modeChoices = []model.WatchMode{model.WatchTell, model.WatchFetch}
	wantChoices = []model.Quality{model.QualityLossless, model.QualityHiRes, model.QualityLossy}
)

type kindBox struct {
	Kind string
	On   bool
}

type watchedRow struct {
	watch.Profile
	Boxes []kindBox
	Modes []model.WatchMode
	Wants []model.Quality
}

type artistsData struct {
	Fresh       newsList
	Announced   newsList
	Watched     []watchedRow
	Query       string
	What        model.WatchKind // the search is for
	Whats       []model.WatchKind
	Search      watch.Search
	Suggestions []watch.Suggestion // of this page
	Favourites  bool
	Unread      error // why the favourites are not known, or nil
	All         int   // suggestions on all pages
	Back, More  string
}

func (s *server) artistsPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.artists.Overview()
	if err != nil {
		s.fail(w, err)
		return
	}

	params := r.URL.Query()
	data := artistsData{Fresh: shownNews(found.Fresh), Announced: shownNews(found.Announced), Query: params.Get(queryField), All: len(found.Suggestions),
		Favourites: found.Favourites, Unread: found.Unread}
	data.Fresh.CanFetch = found.CanFetch
	data.What, data.Whats = watchKind(params.Get(whatField)), whatChoices
	data.Search = s.artists.Searched(data.What, data.Query)
	for _, profile := range found.Watched {
		row := watchedRow{Profile: profile, Modes: modeChoices, Wants: wantChoices}
		for _, kind := range kindChoices {
			row.Boxes = append(row.Boxes, kindBox{Kind: kind, On: slices.Contains(profile.Kinds, kind)})
		}
		data.Watched = append(data.Watched, row)
	}

	page, _ := strconv.Atoi(params.Get("seite"))
	page = min(max(page, 0), data.All/suggestionsPage) // a made-up big page would overflow
	data.Suggestions = found.Suggestions[min(page*suggestionsPage, data.All):min((page+1)*suggestionsPage, data.All)]
	if (page+1)*suggestionsPage < data.All {
		data.More = with(params, "seite", strconv.Itoa(page+1))
	}
	if page > 0 {
		data.Back = with(params, "seite", strconv.Itoa(page-1))
	}
	s.render(w, r, "kuenstler", "watch.title", data)
}

// watchKind is what a form or an address names; nothing is an artist.
func watchKind(name string) model.WatchKind {
	return cmp.Or(model.WatchKind(name), model.WatchArtist)
}

func shownNews(all []model.News) newsList {
	shown := min(len(all), newsShown)
	return newsList{Rows: all[:shown], More: len(all) - shown}
}

func (s *server) artistPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.artists.Discography(r.PathValue(idField))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, r, "diskografie", "watch.title", found)
}

func (s *server) watchArtists(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, artistsLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var picked []model.Artist
	for _, id := range r.PostForm[idField] {
		picked = append(picked, model.Artist{ID: id, Name: r.PostForm.Get(namePrefix + id)})
	}
	s.toArtists(w, r, artistsPath, s.artists.Watch(watchKind(r.PostForm.Get(whatField)), picked))
}

func (s *server) searchArtist(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	query := strings.TrimSpace(r.PostFormValue(queryField))
	what := watchKind(r.PostFormValue(whatField))
	back := artistsPath + "?" + url.Values{queryField: {query}, whatField: {string(what)}}.Encode() + "#" + queryField
	s.toArtists(w, r, back, s.artists.AskSearch(what, query))
}

func (s *server) hideRelease(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	s.toArtists(w, r, artistsPath, s.artists.Hide(r.PostFormValue(idField)))
}

func (s *server) setProfile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	kinds := slices.DeleteFunc(slices.Clone(kindChoices), func(kind string) bool { return !slices.Contains(r.PostForm[kindField], kind) })
	s.toArtists(w, r, artistsPath, s.artists.SetProfile(model.Watched{
		ID: r.PathValue(idField), Kinds: kinds, Since: r.PostForm.Get(sinceField),
		Mode: model.WatchMode(r.PostForm.Get(modeField)), Quality: model.Quality(r.PostForm.Get(wantField)),
	}))
}

// fetchRelease hands a release to the downloads and goes back to where the
// button was.
func (s *server) fetchRelease(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	id := r.PathValue(idField)
	back := artistsPath + "/" + url.PathEscape(id)
	if r.PostFormValue(listField) != "" {
		back = artistsPath
	}
	s.toArtists(w, r, back, s.artists.Fetch(id, r.PostFormValue(groupField)))
}

// askReleases goes back to the artist's page, which shows how it went.
func (s *server) askReleases(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(idField)
	s.toArtists(w, r, artistsPath+"/"+url.PathEscape(id), s.artists.AskReleases(id))
}

func (s *server) unwatch(w http.ResponseWriter, r *http.Request) {
	s.toArtists(w, r, artistsPath, s.artists.Unwatch(r.PathValue(idField)))
}

// toArtists goes on after a form of these pages.
func (s *server) toArtists(w http.ResponseWriter, r *http.Request, back string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// kindName writes a kind, or several as "Album · Live", in the reader's
// language; one without a text stays as MusicBrainz names it.
func kindName(lang i18n.Lang, kind string) string {
	if kind == "" {
		return i18n.T(lang, "watch.kind.none")
	}
	parts := strings.Split(kind, " · ")
	for i, part := range parts {
		key := "watch.kind." + part
		if name := i18n.T(lang, key); name != key {
			parts[i] = name
		}
	}
	return strings.Join(parts, " · ")
}

// albumArtist is the one MusicBrainz artist an album is by, or "".
func albumArtist(entry model.Entry) string {
	if len(entry.Tracks) == 0 {
		return ""
	}
	ids := entry.Tracks[0].Tags[model.TagAlbumArtistID]
	if len(ids) != 1 || ids[0] == model.VariousArtistsID || !watch.ValidID(ids[0]) {
		return ""
	}
	return ids[0]
}
