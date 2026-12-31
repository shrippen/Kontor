package web

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// The page of the watched artists, labels and series (B-01, B-02, B-05) and that of one artist (L-06).
const (
	artistsPath = "/kuenstler" // of one artist, and of the forms

	suggestionsPage = 50
	artistsLimit    = 1 << 16 // of the form that watches a page of suggestions

	idField    = "id"
	namePrefix = "name." // name.<id> is the name of an artist to watch
	kindField  = "art"
	sinceField = "ab"
	modeField  = "modus"
	wantField  = "qualitaet"
	groupField = "werk"
	listField  = "liste" // the view of the news the button is on, or ""
	ofField    = "von"   // the artist whose page the button is on, or ""
	queryField = "suche"
	whatField  = "was" // artist, label or series

	missingLook = "fehlt" // the look of a discography without what is there
)

// kindChoices are the boxes of a profile, primary kinds first.
var kindChoices = []string{model.KindAlbum, model.KindEP, model.KindSingle,
	model.KindLive, model.KindCompilation, model.KindSoundtrack, model.KindRemix}

// whatChoices are the choices of a search, as the page lists them.
var whatChoices = []model.WatchKind{model.WatchArtist, model.WatchLabel, model.WatchSeries}

type kindBox struct {
	Kind string
	On   bool
}

// choice is a box or an option of a profile with its text in the reader's
// language.
type choice struct {
	Value string
	Label string
	On    bool
}

type watchedRow struct {
	watch.Profile
	Boxes []choice
	Modes []choice
	Wants []choice
}

// profileTexts are the choices of a profile with none taken. They are looked
// up once for a page: with 500 profiles the texts took most of its time.
type profileTexts struct {
	kinds, modes, wants []choice
}

func newProfileTexts(lang i18n.Lang) profileTexts {
	var texts profileTexts
	for _, kind := range kindChoices {
		texts.kinds = append(texts.kinds, choice{Value: kind, Label: kindName(lang, kind)})
	}
	for _, mode := range model.WatchModes {
		texts.modes = append(texts.modes, choice{Value: string(mode), Label: i18n.T(lang, "watch.mode."+string(mode))})
	}
	for _, want := range model.WatchQualities {
		texts.wants = append(texts.wants, choice{Value: string(want), Label: i18n.T(lang, "value."+string(want))})
	}
	return texts
}

func (p profileTexts) row(profile watch.Profile) watchedRow {
	return watchedRow{Profile: profile, Boxes: taken(p.kinds, profile.Kinds...),
		Modes: taken(p.modes, string(profile.Mode)), Wants: taken(p.wants, string(profile.Quality))}
}

// taken are the choices with these values on.
func taken(choices []choice, values ...string) []choice {
	out := slices.Clone(choices)
	for i := range out {
		out[i].On = slices.Contains(values, out[i].Value)
	}
	return out
}

type watchedData struct {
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

// Asking says whether a watched one is asked for its releases.
func (d watchedData) Asking() bool {
	return slices.ContainsFunc(d.Watched, func(row watchedRow) bool { return row.Asking })
}

func (s *server) watchedPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Artists.Overview()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	params := r.URL.Query()
	data := watchedData{Query: params.Get(queryField), All: len(found.Suggestions), Favourites: found.Favourites, Unread: found.Unread}
	data.What, data.Whats = watchKind(params.Get(whatField)), whatChoices
	data.Search = s.Artists.Searched(data.What, data.Query)
	texts := newProfileTexts(langOf(r))
	for _, profile := range found.Watched {
		data.Watched = append(data.Watched, texts.row(profile))
	}

	suggested, part := cutList(found.Suggestions, suggestionsPage, pageAddress(params, pageField, ""))
	data.Suggestions, data.Back, data.More = suggested, part.Back, part.More
	s.render(w, r, "beobachtet", "watch.watched", data)
}

// watchKind is what a form or an address names; nothing is an artist.
func watchKind(name string) model.WatchKind {
	return cmp.Or(model.WatchKind(name), model.WatchArtist)
}

// discographyData is the page of an artist; Sections hides the field of that
// name while only the missing show.
type discographyData struct {
	watch.Discography
	Sections []model.Section
	Looks    []look
	Missing  bool
	Portrait bool // the library has albums to put a picture on
}

func (s *server) artistPage(w http.ResponseWriter, r *http.Request) {
	found, err := s.Artists.Discography(r.PathValue(idField))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	params := r.URL.Query()
	data := discographyData{Discography: found, Sections: found.Sections, Looks: looks(params, "watch.all", "watch.missing", missingLook), Missing: params.Get(lookParam) == missingLook}
	if data.Missing {
		data.Sections = missing(found.Sections)
	}
	if found.Kind == model.WatchArtist {
		data.Portrait, err = s.Library.Portrayable(found.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "diskografie", "watch.title", data)
}

// missing leaves the works the library lacks; a section without any goes.
func missing(sections []model.Section) []model.Section {
	var out []model.Section
	for _, section := range sections {
		section.Works = slices.DeleteFunc(slices.Clone(section.Works), func(work model.Work) bool { return work.Folder != "" })
		if len(section.Works) > 0 {
			out = append(out, section)
		}
	}
	return out
}

func (s *server) watchArtists(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, artistsLimit) {
		return
	}
	var picked []model.Artist
	for _, id := range r.PostForm[idField] {
		picked = append(picked, model.Artist{ID: id, Name: r.PostForm.Get(namePrefix + id)})
	}
	s.goOn(w, r, watchedPath, s.Artists.Watch(watchKind(r.PostForm.Get(whatField)), picked))
}

func (s *server) searchArtist(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	query := strings.TrimSpace(r.PostFormValue(queryField))
	what := watchKind(r.PostFormValue(whatField))
	back := watchedPath + "?" + url.Values{queryField: {query}, whatField: {string(what)}}.Encode() + "#" + queryField
	s.goOn(w, r, back, s.Artists.AskSearch(what, query))
}

func (s *server) hideRelease(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id := r.PostFormValue(idField)
	var back string
	var err error
	if artist := r.PostFormValue(ofField); artist != "" {
		back, err = s.besidesWork(artist, r.PostFormValue(lookParam), id)
	} else {
		back, err = s.besides(r.PostFormValue(listField), id)
	}

	if err == nil {
		err = s.Artists.Hide(id)
	}
	s.goOn(w, r, back, err)
}

// besides is the address a view of the news goes on at once a release is
// gone from it.
func (s *server) besides(view, id string) (string, error) {
	found, err := s.Artists.Overview()
	if err != nil {
		return "", err
	}
	back, list := newsView(view), found.Fresh
	if back == soonPath {
		list = found.Announced
	}

	ids := make([]string, len(list))
	for i, n := range list {
		ids[i] = n.Group.ID
	}
	// The page of the one it goes on at, which moves up once id is gone.
	if at := slices.Index(ids, id); at >= 0 {
		back += onPage("?", min(at, len(ids)-2)/newsShown)
	}
	return besideIn(back, ids, id), nil
}

// besidesWork is the same for the page of an artist, where only the releases
// without a date can be hidden: it goes on among them.
func (s *server) besidesWork(artist, look, id string) (string, error) {
	found, err := s.Artists.Discography(artist)
	if err != nil {
		return "", err
	}
	var ids []string
	for _, section := range found.Sections {
		for _, work := range section.Works {
			if work.Dateless {
				ids = append(ids, work.Group.ID)
			}
		}
	}

	back := artistsPath + "/" + url.PathEscape(artist)
	if look == missingLook {
		back += "?" + lookParam + "=" + missingLook
	}
	return besideIn(back, ids, id), nil
}

// besideIn is the address of a list once id is gone from it: at the next
// one, else the one before, else at the top. It is read before the release
// is hidden. The address is built here, none comes with the form.
func besideIn(back string, ids []string, id string) string {
	at := slices.Index(ids, id)
	switch {
	case at < 0 || len(ids) == 1:
		return back
	case at+1 < len(ids):
		at++
	default:
		at--
	}
	return back + "#" + url.PathEscape(ids[at])
}

func (s *server) setProfile(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	kinds := slices.DeleteFunc(slices.Clone(kindChoices), func(kind string) bool { return !slices.Contains(r.PostForm[kindField], kind) })
	s.goOn(w, r, watchedPath, s.Artists.SetProfile(model.Watched{
		ID: r.PathValue(idField), Kinds: kinds, Since: r.PostForm.Get(sinceField),
		Mode: model.WatchMode(r.PostForm.Get(modeField)), Quality: model.Quality(r.PostForm.Get(wantField)),
	}))
}

// fetchRelease hands a release to the downloads and goes back to where the
// button was.
func (s *server) fetchRelease(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id, group := r.PathValue(idField), r.PostFormValue(groupField)
	back := artistsPath + "/" + url.PathEscape(id)
	if r.PostFormValue(lookParam) == missingLook {
		back += "?" + lookParam + "=" + missingLook
	}
	if view := r.PostFormValue(listField); view != "" {
		back = newsView(view) + onPage("?", pageAsked(r.URL.Query()))
	}
	s.goOn(w, r, back+"#"+url.PathEscape(group), s.Artists.Fetch(id, group))
}

// askReleases goes back to the artist's page, which shows how it went.
func (s *server) askReleases(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(idField)
	s.goOn(w, r, artistsPath+"/"+url.PathEscape(id), s.Artists.AskReleases(id))
}

func (s *server) unwatch(w http.ResponseWriter, r *http.Request) {
	s.goOn(w, r, watchedPath, s.Artists.Unwatch(r.PathValue(idField)))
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

// typeKinds are the kinds MusicBrainz has, as the texts are named.
var typeKinds = slices.Concat(waiting.Kinds, waiting.Secondary)

// typeName writes the type of an album as its tag has it, "album; live", as
// "Album · Live"; a word without a text stays.
func typeName(lang i18n.Lang, tag string) string {
	parts := strings.Split(tag, ";")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		parts[i] = part
		for _, kind := range typeKinds {
			if strings.EqualFold(kind, part) {
				parts[i] = kindName(lang, kind)
			}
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
