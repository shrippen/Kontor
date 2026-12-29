// Package web serves the pages. A page reads only what the catalogue
// holds; nothing waits for the music folders or the network.
package web

import (
	"compress/gzip"
	"embed"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/auth"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/discover"
	"kontor/internal/services/fetch"
	healthsrv "kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/services/menu"
	"kontor/internal/services/originals"
	"kontor/internal/services/volumes"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// HealthPath answers while the server runs.
const HealthPath = "/healthz"

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var static embed.FS

// staticAge lets browsers keep styles, scripts and fonts for a day.
const staticAge = "public, max-age=86400"

// coverAge lets browsers keep a small cover for an hour; a new scan may
// change it.
const coverAge = "private, max-age=3600"

type server struct {
	library   *library.Service
	albumCare *albumcare.Service
	books     *books.Service
	care      *bookcare.Care // of the shelves of books
	backup    *originals.Service
	inbox     *inbox.Service
	history   *history.Service
	artists   *watch.Service
	fetch     *fetch.Service
	waiting   *waiting.Service
	lyrics    *lyrics.Service
	auth      *auth.Service
	counts    *menu.Service
	health    *healthsrv.Service
	finds     *discover.Service // nothing the library lacks is looked for by others
	volumes   *volumes.Service
	runs      Runs
	chores    func() []model.Chore // at work now
	trusted   []netip.Prefix       // proxies whose X-Forwarded-For counts
	pages     map[string]*template.Template
}

// Parts are what the pages are made of.
type Parts struct {
	Library   *library.Service
	AlbumCare *albumcare.Service
	Books     *books.Service
	Care      *bookcare.Care
	Originals *originals.Service
	Inbox     *inbox.Service
	History   *history.Service
	Artists   *watch.Service
	Fetch     *fetch.Service
	Waiting   *waiting.Service
	Lyrics    *lyrics.Service
	Auth      *auth.Service
	Counts    *menu.Service
	Health    *healthsrv.Service
	Finds     *discover.Service
	Volumes   *volumes.Service // of series of audiobooks
	Trusted   []netip.Prefix   // proxies that may name the sender of a request
	Runs      Runs
	Chores    func() []model.Chore // the runs of Kontor itself that are at work
}

// Handler returns all routes.
func Handler(p Parts) http.Handler {
	s := &server{library: p.Library, albumCare: p.AlbumCare, books: p.Books, care: p.Care, backup: p.Originals, inbox: p.Inbox, history: p.History, artists: p.Artists, fetch: p.Fetch, waiting: p.Waiting, lyrics: p.Lyrics, auth: p.Auth, counts: p.Counts, health: p.Health, finds: p.Finds, volumes: p.Volumes, trusted: p.Trusted, runs: p.Runs, chores: p.Chores, pages: parse()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})

	files, _ := fs.Sub(static, "static")
	assets := http.FileServerFS(files)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", staticAge)
		assets.ServeHTTP(w, r)
	})))

	mux.Handle(apiPrefix, s.api())
	mux.HandleFunc("GET "+tokensPath, s.tokensPage)
	mux.HandleFunc("POST "+tokensPath, s.newToken)
	mux.HandleFunc("POST "+tokensPath+"/widerrufen", s.revokeToken)
	s.findRoutes(mux)
	mux.HandleFunc("GET /bibliothek", s.wall)
	mux.HandleFunc("POST "+pickPath, s.pickAlbums)
	s.manyRoutes(mux)
	s.newsRoutes(mux)
	mux.HandleFunc("GET /auswertung", s.stats)
	mux.HandleFunc("GET /wartung", s.upkeep)
	mux.HandleFunc("GET "+healthPage, s.healthPage)
	s.diagnosisRoutes(mux)
	mux.HandleFunc("GET "+foldersPath, s.foldersPage)
	mux.HandleFunc("GET "+foldersPath+"/{folder...}", s.foldersPage)
	s.tagRoutes(mux)
	s.inboxRoutes(mux)
	mux.HandleFunc("GET "+historyPath, s.historyPage)
	mux.HandleFunc("GET "+historyPath+"/{id}", s.changePage)
	mux.HandleFunc("POST "+historyPath+"/{id}/zuruecknehmen", s.undo)
	mux.HandleFunc("POST "+historyPath+"/{id}/erneut", s.retry)
	s.albumRoutes(mux)
	mux.HandleFunc("GET "+signInPath, s.signInPage)
	mux.HandleFunc("POST "+signInPath, s.signIn)
	mux.HandleFunc("GET "+oidcPath, s.oidcStart)
	mux.HandleFunc("GET "+oidcReturnPath, s.oidcReturn)
	mux.HandleFunc("POST /abmelden", s.signOut)
	mux.HandleFunc("GET "+statePath, s.scanState)
	mux.HandleFunc("GET "+activityPath, s.activityPage)
	s.lyricsRoutes(mux)
	s.bookRoutes(mux)
	s.pictureRoutes(mux)
	s.originalsRoutes(mux)
	s.trashRoutes(mux)
	s.fetchRoutes(mux)
	s.entryRoutes(mux)
	s.pairRoutes(mux)
	s.arrivalRoutes(mux)
	s.discoverRoutes(mux)
	s.soundRoutes(mux)

	// A form from another site must not store albums with the owner's cookie.
	return guarded(swappable(limitBody(foreignGuard(s.guard(pagedRefusals(mux))), bodyTimeout)))
}

// newsRoutes are the pages of new releases and of artists.
func (s *server) newsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+newsPath, s.newsPage)
	mux.HandleFunc("GET "+soonPath, s.soonPage)
	mux.HandleFunc("GET "+watchedPath, s.watchedPage)
	mux.HandleFunc("GET "+artistsPath, oldArtists)
	mux.HandleFunc("GET "+artistsPath+"/{id}", s.artistPage)
	mux.HandleFunc("POST "+artistsPath+"/beobachten", s.watchArtists)
	mux.HandleFunc("POST "+artistsPath+"/suchen", s.searchArtist)
	mux.HandleFunc("POST "+artistsPath+"/ausblenden", s.hideRelease)
	mux.HandleFunc("POST "+artistsPath+"/{id}/profil", s.setProfile)
	mux.HandleFunc("POST "+artistsPath+"/{id}/fragen", s.askReleases)
	mux.HandleFunc("POST "+artistsPath+"/{id}/nicht-mehr", s.unwatch)
	mux.HandleFunc("POST "+artistsPath+"/{id}/holen", s.fetchRelease)
}

// inboxRoutes are the inbox and what its forms ask for.
func (s *server) inboxRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /eingang", s.inboxPage)
	mux.HandleFunc("GET "+inboxStandPath, s.inboxStand)
	mux.HandleFunc("GET "+musicCoverPath, s.musicCover)
	mux.HandleFunc("GET "+planCoverPath, s.planCover)
	mux.HandleFunc("POST /eingang/vorschau", s.preview)
	mux.HandleFunc("POST /eingang/einlagern", s.store)
	mux.HandleFunc("POST /eingang/vorschau-alle", s.previewAll)
	mux.HandleFunc("POST /eingang/einlagern-alle", s.storeAll)
	mux.HandleFunc("POST /eingang/verschieben-alle", s.moveAll)
	mux.HandleFunc("POST /eingang/loeschen-alle", s.trashAll)
	mux.HandleFunc("POST /eingang/teilen", s.split)
	mux.HandleFunc("POST /eingang/suchen-alle", s.searchAll)
	mux.HandleFunc("POST /eingang/quelle", s.source)
	mux.HandleFunc("POST /eingang/freigeben", s.endRest)
	mux.HandleFunc("POST "+uploadPath, s.upload)
}

// findRoutes are the start and the search from anywhere.
func (s *server) findRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.shelf)
	mux.HandleFunc("GET "+quickPath, s.quickPage)
}

// albumRoutes are the page of an album and the editing of its tags.
func (s *server) albumRoutes(mux *http.ServeMux) {
	s.toneRoutes(mux)
	mux.HandleFunc("GET /album/{folder...}", s.album)
	mux.HandleFunc("GET /cover/{folder...}", s.cover)
	mux.HandleFunc("GET /tags/{folder...}", s.editPage)
	mux.HandleFunc("POST /tags/{folder...}", s.edit)
	mux.HandleFunc("POST /tags-schreiben/{folder...}", s.write)
}

// tagRoutes are the pages of the rules and of what MusicBrainz says about tags.
func (s *server) tagRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+rulesPath, s.rulesPage)
	mux.HandleFunc("POST "+rulesPath, s.tryRules)
	mux.HandleFunc("POST "+rulesSave, s.saveRules)
	mux.HandleFunc("GET "+tagRulesPath, s.tagRulesPage)
	mux.HandleFunc("POST "+tagRulesPath, s.tryTagRules)
	mux.HandleFunc("POST "+tagRulesSave, s.saveTagRules)
	mux.HandleFunc("POST "+genresRun, s.askGenres)
	mux.HandleFunc("GET "+artistRulesPath, s.artistRulesPage)
	mux.HandleFunc("POST "+artistRulesPath, s.tryArtistRules)
	mux.HandleFunc("POST "+artistRulesSave, s.saveArtistRules)
	mux.HandleFunc("GET "+revisedPath, s.revisedPage)
	mux.HandleFunc("POST "+revisedPath+"/ausblenden", s.hideRevised)
	mux.HandleFunc("POST "+hideFakePath, s.hideFake)
	mux.HandleFunc("POST "+showFakesPath, s.showFakes)
	mux.HandleFunc("POST "+hideHeardPath, s.hideHeard)
	mux.HandleFunc("POST "+showHeardPath, s.showHeard)
	mux.HandleFunc("GET "+lossyPath, s.lossyPage)
	mux.HandleFunc("POST "+lossyPath+"/ausblenden", s.hideLossy)
	mux.HandleFunc("POST "+lossyPath+"/einblenden", s.showLossy)
	mux.HandleFunc("POST "+revisedShow, s.showRevised)
	mux.HandleFunc("GET "+comparePath+"{folder...}", s.comparePage)
	mux.HandleFunc("POST "+comparePath+"{folder...}", s.take)
	mux.HandleFunc("POST "+askPath+"{folder...}", s.fetchCompared)
	mux.HandleFunc("POST "+guardPath+"{folder...}", s.keepField)
}

// parse reads every page together with the frame around it, once: they are part
// of the program, and each server of a test would read them again.
var parse = sync.OnceValue(func() map[string]*template.Template {
	out := map[string]*template.Template{}
	for _, page := range []string{"auswertung", "regal", "bibliothek", "album", "buecher", "buch", "buchwartung", "buchfrage", "anmelden", "wartung", "regeln", "tagregeln", "namen", "ordner", "eintraege", "eingang", "hoerbuch", "bestaetigen", "verlauf", "aenderung", "neues", "angekuendigt", "beobachtet", "diskografie", "nachschub", "eintragen", "vgmdb", "tags", "originale", "abgleich", "zugang", "liedtexte", "liedtext", "klartext", "auswahltags", "auswahltexte", "entdecken", "durchgang", "schreibweisen", "bilder", "zuordnen", "lautheit", "doppelte", "gesundheit", "diagnose", "papierkorb", "suche", "endungen", "qualitaet", "laeuft", "buchaenderung"} {
		t := template.New("layout.html").Funcs(funcs)
		out[page] = template.Must(t.ParseFS(templateFiles, "templates/layout.html", "templates/parts.html", "templates/blocks.html", "templates/"+page+".html"))
	}
	return out
})

// view is what every page gets: its language, which page it is, its data.
type view struct {
	Lang  i18n.Lang
	Page  string
	Title string
	Data  any
	Scan  library.Progress
	Books []string   // the libraries of audiobooks
	Shelf string     // the one of them the page is about, or ""
	Shut  model.Shut // the folders of its library, or of the music, that nobody may look into
	Menu  menu.Counts
	Keys  []keyHint // of the list "?" opens
	// Activity is what Kontor does, for the sign in the header.
	Activity load

	Counted bool // Menu holds the numbers; they can be missing
}

// signInView is the page without a menu: nobody is signed in.
const signInView = "anmelden"

func (s *server) render(w http.ResponseWriter, r *http.Request, page, title string, data any) {
	s.renderAs(w, r, http.StatusOK, page, title, data)
}

// renderAs is render with another status; the status goes out after the
// headers, else the browser gets gzip without being told.
func (s *server) renderAs(w http.ResponseWriter, r *http.Request, status int, page, title string, data any) {
	s.show(w, r, status, view{Page: page, Title: title, Data: data, Scan: s.library.Progress()})
}

// shutIn are the folders nobody may look into, of the music for "".
func (s *server) shutIn(library string) (model.Shut, error) {
	if library == "" {
		return s.library.Shut()
	}
	return s.books.Shut(library)
}

// show writes a page; it fills in what all have in common.
func (s *server) show(w http.ResponseWriter, r *http.Request, status int, v view) {
	v.Lang, v.Books = i18n.Pick(r.Header.Get("Accept-Language")), s.books.Names()
	shut, err := s.shutIn(v.Shelf)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Shut = shut.Told()
	v.Keys = pageKeys()
	s.count(&v)
	if v.Page != signInView {
		v.Activity = s.doing().load(v.Lang)
	}
	var out strings.Builder
	err = s.pages[v.Page].Execute(&out, v)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Else "back" shows the page to whoever comes after the owner signed out.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.WriteHeader(status)
		io.WriteString(w, out.String())
		return
	}

	// The shelf is 1.3 MB of spines for 6,600 albums, 0.2 MB packed.
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	packed := gzip.NewWriter(w)
	io.WriteString(packed, out.String())
	packed.Close()
}

// count fills in the numbers of the menu. A page opens without them when one
// cannot be counted: the owner may need just this page to put things right.
func (s *server) count(v *view) {
	if v.Page == signInView {
		return // nobody is signed in
	}
	need := menu.Roughly
	switch menuOf[v.Page] {
	case menuInbox, menuNews, menuUpkeep:
		need = menu.Exactly
	}
	counts, err := s.counts.Counts(need)
	if err != nil {
		slog.Error("menu without numbers", "err", err)
		return
	}
	v.Menu, v.Counted = counts, true
}

// statusOf answers each kind of error of a service; one without a kind is a 500.
var statusOf = map[model.Kind]int{
	model.KindNotFound:    http.StatusNotFound,
	model.KindBadInput:    http.StatusBadRequest,
	model.KindUnavailable: http.StatusConflict,
}

func (s *server) cover(w http.ResponseWriter, r *http.Request) {
	thumb, err := s.library.Thumb(folderOf(r))
	s.picture(w, r, thumb, err)
}

// picture answers with a small cover, or that there is none.
func (s *server) picture(w http.ResponseWriter, r *http.Request, thumb []byte, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(thumb) == 0 {
		notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", coverAge)
	w.Write(thumb)
}
