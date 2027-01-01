// Package web serves the pages. A page reads only what the catalogue
// holds; nothing waits for the music folders or the network.
package web

import (
	"compress/gzip"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/auth"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/books"
	"kontor/internal/services/concerts"
	"kontor/internal/services/discover"
	"kontor/internal/services/fetch"
	healthsrv "kontor/internal/services/health"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
	"kontor/internal/services/menu"
	"kontor/internal/services/originals"
	"kontor/internal/services/setup"
	"kontor/internal/services/supply"
	"kontor/internal/services/volumes"
	"kontor/internal/services/waiting"
	"kontor/internal/services/watch"
)

// HealthPath answers while the server runs.
const HealthPath = "/healthz"

// coverAge lets browsers keep a small cover for an hour; a new scan may
// change it.
const coverAge = "private, max-age=3600"

type server struct {
	Parts
	pages map[string]*template.Template
	boot  string // another after each start; a page tells by it that one is over
}

// Parts are what the pages are made of.
type Parts struct {
	Library   *library.Service
	AlbumCare *albumcare.Service
	Books     *books.Service
	Care      *bookcare.Care // of the shelves of books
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
	Finds     *discover.Service // nothing the library lacks is looked for by others
	Volumes   *volumes.Service  // of series of audiobooks
	Concerts  *concerts.Service // of the artists of the owner
	Trusted   []netip.Prefix    // proxies that may name the sender of a request
	Runs      Runs
	Chores    func() []model.Chore // the runs of Kontor itself that are at work
	Setup     *setup.Service
	SignInKey string // of the keys in Setup, that of the sign-in; the others are of services
	Supply    *supply.Service
	Version   string // of the program, as the build names it
}

// Handler returns all routes.
func Handler(p Parts) http.Handler {
	s := &server{Parts: p, pages: parse(), boot: strconv.FormatInt(time.Now().UnixNano(), 36)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})

	mux.Handle("GET /static/", assets())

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
	mux.HandleFunc("GET "+aboutPath, s.aboutPage)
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
	mux.HandleFunc("POST "+signOutPath, s.signOut)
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
	s.concertRoutes(mux)
	s.soundRoutes(mux)
	s.setupRoutes(mux)
	s.pluginRoutes(mux)

	// A form from another site must not store albums with the owner's cookie.
	return guarded(swappable(limitBody(foreignGuard(s.guard(pagedRefusals(mux))), bodyTimeout)))
}

// newsRoutes are the pages of new releases and of artists.
func (s *server) newsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+newsPath, s.newsPage)
	mux.HandleFunc("GET "+soonPath, s.soonPage)
	mux.HandleFunc("GET "+watchedPath, s.watchedPage)
	mux.HandleFunc("GET "+artistsPath, s.artistByName)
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
	mux.HandleFunc("GET "+inboxPath, s.inboxPage)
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
	mux.HandleFunc("POST "+rulesStage, s.stageRules)
	mux.HandleFunc("POST "+builderPath, s.buildRules)
	mux.HandleFunc("GET "+tagRulesPath, s.tagRulesPage)
	mux.HandleFunc("POST "+tagRulesPath, s.tryTagRules)
	mux.HandleFunc("POST "+tagRulesStage, s.stageTagRules)
	mux.HandleFunc("POST "+genresRun, s.askGenres)
	mux.HandleFunc("GET "+artistRulesPath, s.artistRulesPage)
	mux.HandleFunc("POST "+artistRulesPath, s.tryArtistRules)
	mux.HandleFunc("POST "+artistRulesStage, s.stageArtistRules)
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
	for _, page := range []string{"auswertung", "regal", "bibliothek", "album", "buecher", "buch", "buchwartung", "buchfrage", "anmelden", "wartung", "regeln", "tagregeln", "namen", "buchregeln", "ordner", "eintraege", "eingang", "hoerbuch", "bestaetigen", "verlauf", "aenderung", "neues", "angekuendigt", "beobachtet", "diskografie", "kuenstler", "nachschub", "eintragen", "vgmdb", "tags", "originale", "abgleich", "zugang", "liedtexte", "liedtext", "klartext", "auswahltags", "auswahltexte", "entdecken", "konzerte", "durchgang", "schreibweisen", "bilder", "zuordnen", "lautheit", "doppelte", "gesundheit", "diagnose", "papierkorb", "suche", "endungen", "qualitaet", "laeuft", "buchaenderung", "ueber", "einstellungen", "plugins", "neustart"} {
		t := template.New("layout.html").Funcs(funcs)
		out[page] = template.Must(t.ParseFS(versionedFS{templateFiles}, "templates/layout.html", "templates/parts.html", "templates/blocks.html", "templates/pathbuilder.html", "templates/"+page+".html"))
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

	Topic      string // of the settings, for a page of theirs
	NewPlugins int    // plugins in place that have a newer version
	Drafts     int    // changes of the settings that wait to be saved

	Mark    string // the name of outCookie, for static/signedout.js
	Version string // of the program
	Counted bool   // Menu holds the numbers; they can be missing
}

// signInView is the page without a menu: nobody is signed in.
const signInView = "anmelden"

func (s *server) render(w http.ResponseWriter, r *http.Request, page, title string, data any) {
	s.renderAs(w, r, http.StatusOK, page, title, data)
}

// renderAs is render with another status; the status goes out after the
// headers, else the browser gets gzip without being told.
func (s *server) renderAs(w http.ResponseWriter, r *http.Request, status int, page, title string, data any) {
	s.show(w, r, status, view{Page: page, Title: title, Data: data, Scan: s.Library.Progress()})
}

// shutIn are the folders nobody may look into, of the music for "".
func (s *server) shutIn(library string) (model.Shut, error) {
	if library == "" {
		return s.Library.Shut()
	}
	return s.Books.Shut(library)
}

// show writes a page; it fills in what all have in common.
func (s *server) show(w http.ResponseWriter, r *http.Request, status int, v view) {
	v.Lang, v.Books = langOf(r), s.Books.Names()
	shut, err := s.shutIn(v.Shelf)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v.Shut = shut.Told()
	v.Keys, v.Mark, v.Version = pageKeys(), outName(r), s.Version
	s.count(&v)
	if s.Setup != nil {
		v.Drafts = s.Setup.Count()
	}
	if s.Supply != nil {
		v.NewPlugins = s.Supply.News()
	}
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
	w.Header().Set("Vary", "Accept-Encoding")
	if !takesGzip(r) {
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
	counts, err := s.Counts.Counts(need)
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
	thumb, err := s.Library.Thumb(folderOf(r))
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
