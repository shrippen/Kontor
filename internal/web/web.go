// Package web serves the pages. A page reads only what the catalogue
// holds; nothing waits for the music folders or the network.
package web

import (
	"compress/gzip"
	"embed"
	"errors"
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
	"kontor/internal/services/auth"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/fetch"
	"kontor/internal/services/history"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/menu"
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
	library *library.Service
	books   *books.Service
	inbox   *inbox.Service
	history *history.Service
	artists *watch.Service
	fetch   *fetch.Service
	waiting *waiting.Service
	auth    *auth.Service
	counts  *menu.Service
	trusted []netip.Prefix // proxies whose X-Forwarded-For counts
	pages   map[string]*template.Template
}

// Handler returns all routes. trusted are the proxies that may name the sender
// of a request.
func Handler(lib *library.Service, novels *books.Service, in *inbox.Service, past *history.Service, artists *watch.Service, supply *fetch.Service, entries *waiting.Service, signIn *auth.Service, counts *menu.Service, trusted []netip.Prefix) http.Handler {
	s := &server{library: lib, books: novels, inbox: in, history: past, artists: artists, fetch: supply, waiting: entries, auth: signIn, counts: counts, trusted: trusted, pages: parse()}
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

	mux.HandleFunc("GET /{$}", s.shelf)
	mux.HandleFunc("GET /bibliothek", s.wall)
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
	mux.HandleFunc("GET /auswertung", s.stats)
	mux.HandleFunc("GET /wartung", s.upkeep)
	mux.HandleFunc("GET "+foldersPath, s.foldersPage)
	mux.HandleFunc("GET "+foldersPath+"/{folder...}", s.foldersPage)
	mux.HandleFunc("GET "+rulesPath, s.rulesPage)
	mux.HandleFunc("POST "+rulesPath, s.tryRules)
	mux.HandleFunc("POST "+rulesSave, s.saveRules)
	mux.HandleFunc("GET "+revisedPath, s.revisedPage)
	mux.HandleFunc("POST "+revisedPath+"/ausblenden", s.hideRevised)
	mux.HandleFunc("GET /eingang", s.inboxPage)
	mux.HandleFunc("GET "+musicCoverPath, s.musicCover)
	mux.HandleFunc("POST /eingang/vorschau", s.preview)
	mux.HandleFunc("POST /eingang/einlagern", s.store)
	mux.HandleFunc("POST /eingang/vorschau-alle", s.previewAll)
	mux.HandleFunc("POST /eingang/einlagern-alle", s.storeAll)
	mux.HandleFunc("POST /eingang/verschieben-alle", s.moveAll)
	mux.HandleFunc("POST /eingang/loeschen-alle", s.trashAll)
	mux.HandleFunc("POST /eingang/teilen", s.split)
	mux.HandleFunc("POST /eingang/suchen-alle", s.searchAll)
	mux.HandleFunc("POST /eingang/quelle", s.source)
	mux.HandleFunc("POST "+uploadPath, s.upload)
	mux.HandleFunc("GET "+historyPath, s.historyPage)
	mux.HandleFunc("GET "+historyPath+"/{id}", s.changePage)
	mux.HandleFunc("POST "+historyPath+"/{id}/zuruecknehmen", s.undo)
	mux.HandleFunc("POST "+historyPath+"/{id}/erneut", s.retry)
	mux.HandleFunc("GET /album/{folder...}", s.album)
	mux.HandleFunc("GET /cover/{folder...}", s.cover)
	mux.HandleFunc("GET /tags/{folder...}", s.editPage)
	mux.HandleFunc("POST /tags/{folder...}", s.edit)
	mux.HandleFunc("POST /tags-schreiben/{folder...}", s.write)
	mux.HandleFunc("GET "+signInPath, s.signInPage)
	mux.HandleFunc("POST "+signInPath, s.signIn)
	mux.HandleFunc("POST /abmelden", s.signOut)
	mux.HandleFunc("GET "+statePath, s.scanState)
	s.bookRoutes(mux)
	s.fetchRoutes(mux)
	s.entryRoutes(mux)
	s.arrivalRoutes(mux)

	// A form from another site must not store albums with the owner's cookie.
	return guarded(limitBody(http.NewCrossOriginProtection().Handler(s.guard(mux)), bodyTimeout))
}

// parse reads every page together with the frame around it, once: they are part
// of the program, and each server of a test would read them again.
var parse = sync.OnceValue(func() map[string]*template.Template {
	out := map[string]*template.Template{}
	for _, page := range []string{"auswertung", "regal", "bibliothek", "album", "buecher", "buch", "buchwartung", "buchfrage", "anmelden", "wartung", "regeln", "ordner", "eintraege", "eingang", "hoerbuch", "bestaetigen", "verlauf", "aenderung", "neues", "angekuendigt", "beobachtet", "diskografie", "nachschub", "eintragen", "vgmdb", "tags"} {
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
		s.fail(w, err)
		return
	}
	v.Shut = shut.Told()
	s.count(&v)
	var out strings.Builder
	err = s.pages[v.Page].Execute(&out, v)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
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
	need := menu.Roughly
	switch menuOf[v.Page] {
	case "":
		return // nobody is signed in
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

func (s *server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, fetch.ErrNoDownload) || errors.Is(err, fetch.ErrNoPlugin) || errors.Is(err, watch.ErrNoRelease) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, library.ErrNoAlbum) || errors.Is(err, library.ErrNoFolder) || errors.Is(err, books.ErrNoLibrary) || errors.Is(err, books.ErrNoBook) || errors.Is(err, history.ErrNoChange) || errors.Is(err, waiting.ErrNoFolder) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	switch {
	case errors.Is(err, waiting.ErrDraft), errors.Is(err, books.ErrDraft), errors.Is(err, waiting.ErrAddress), errors.Is(err, fetch.ErrEmpty), errors.Is(err, fetch.ErrAddress), errors.Is(err, fetch.ErrLong), errors.Is(err, watch.ErrID), errors.Is(err, watch.ErrSince), errors.Is(err, watch.ErrChoice), errors.Is(err, watch.ErrQuery), errors.Is(err, library.ErrTagName), errors.Is(err, inbox.ErrNoFolder), errors.Is(err, inbox.ErrNoRelease), errors.Is(err, inbox.ErrNoLane), errors.Is(err, inbox.ErrSource):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case errors.Is(err, books.ErrReadOnly), errors.Is(err, books.ErrNotNow), errors.Is(err, books.ErrNoPlan), errors.Is(err, books.ErrOffer), errors.Is(err, books.ErrProblem), errors.Is(err, waiting.ErrReadOnly), errors.Is(err, waiting.ErrNoDraft), errors.Is(err, waiting.ErrNoDiscogs), errors.Is(err, library.ErrNoSave), errors.Is(err, inbox.ErrReadOnly), errors.Is(err, inbox.ErrFull), errors.Is(err, inbox.ErrNoPlan), errors.Is(err, inbox.ErrNoShelve), errors.Is(err, inbox.ErrNoThere), errors.Is(err, inbox.ErrNested), errors.Is(err, inbox.ErrInside), errors.Is(err, inbox.ErrNoSplit), errors.Is(err, inbox.ErrMoved), errors.Is(err, change.ErrOccupied),
		errors.Is(err, library.ErrReadOnly), errors.Is(err, library.ErrStale), errors.Is(err, library.ErrNoEdit),
		errors.Is(err, history.ErrReadOnly), errors.Is(err, history.ErrNotNow), errors.Is(err, jobs.ErrFull),
		errors.Is(err, fetch.ErrReadOnly), errors.Is(err, fetch.ErrBusy), errors.Is(err, fetch.ErrNotNow), errors.Is(err, fetch.ErrNoKey), errors.Is(err, fetch.ErrNoHit):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	slog.Error("page", "err", err)
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func (s *server) cover(w http.ResponseWriter, r *http.Request) {
	thumb, err := s.library.Thumb(r.PathValue("folder"))
	s.picture(w, r, thumb, err)
}

// picture answers with a small cover, or that there is none.
func (s *server) picture(w http.ResponseWriter, r *http.Request, thumb []byte, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(thumb) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", coverAge)
	w.Write(thumb)
}
