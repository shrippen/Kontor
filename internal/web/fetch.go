package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

// The page that gets albums through plugins (P-01, P-04 to P-06). It is a tab
// of the news; its forms keep the address the page had of old.
const (
	fetchPath = "/nachschub"
	// settingsLimit holds the settings of one plugin, a long secret included.
	settingsLimit = 64 << 10
	// settingField starts the name of a plugin's field in the form.
	settingField = "f."
	// betterKey asks a search for a lossless copy only.
	betterKey = "besser"
)

func (s *server) fetchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+getPath, s.fetchPage)
	mux.HandleFunc("GET "+fetchPath, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, getPath, http.StatusFound) })
	mux.HandleFunc("GET "+fetchPath+"/stand", s.fetchState)
	mux.HandleFunc("POST "+fetchPath+"/suchen", s.fetchSearch)
	mux.HandleFunc("POST "+fetchPath+"/holen", s.fetchQueue)
	mux.HandleFunc("POST "+fetchPath+"/adresse", s.fetchAddress)
	mux.HandleFunc("POST "+fetchPath+"/treffer", s.fetchTake)
	mux.HandleFunc("POST "+fetchPath+"/eintrag/{id}/{was}", s.fetchEntry)
	mux.HandleFunc("POST "+fetchPath+"/plugins", s.fetchReload)
	mux.HandleFunc("POST "+fetchPath+"/plugin/{name}/{was}", s.fetchPlugin)
}

func (s *server) fetchPage(w http.ResponseWriter, r *http.Request) {
	view, err := s.fetch.View()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "nachschub", "fetch.title", view)
}

// fetchState is what the page asks while something runs.
func (s *server) fetchState(w http.ResponseWriter, r *http.Request) {
	stamp, running, err := s.fetch.Running()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		Stamp   string           `json:"stamp"`
		Running []fetch.Progress `json:"running"`
	}{stamp, running})
}

// toFetch goes back to the page after a form.
func (s *server) toFetch(w http.ResponseWriter, r *http.Request, err error) {
	s.goOn(w, r, getPath, err)
}

func (s *server) fetchSearch(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	search := s.fetch.Search
	if r.PostFormValue(betterKey) != "" {
		search = s.fetch.Better
	}
	s.goOn(w, r, getPath+"#holen", search(r.PostFormValue("artist"), r.PostFormValue("title")))
}

func (s *server) fetchQueue(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	_, err := s.fetch.Queue(r.PostFormValue("artist"), r.PostFormValue("title"), "")
	s.toFetch(w, r, err)
}

func (s *server) fetchAddress(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	s.toFetch(w, r, s.fetch.Address(r.PostFormValue("url")))
}

func (s *server) fetchTake(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	search, _ := strconv.Atoi(r.PostFormValue("suche"))
	index, err := strconv.Atoi(r.PostFormValue("treffer"))
	if err != nil {
		index = -1
	}
	s.toFetch(w, r, s.fetch.Take(search, index))
}

// fetchEntry does what a button of a download asks for.
func (s *server) fetchEntry(w http.ResponseWriter, r *http.Request) {
	do, ok := map[string]func(int64) error{
		"anhalten": s.fetch.Pause, "fortsetzen": s.fetch.Resume, "wiederholen": s.fetch.Retry,
		"trotzdem": s.fetch.Anyway, "uebergeben": s.fetch.Hand, "loeschen": s.fetch.Delete,
	}[r.PathValue("was")]
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if !ok || err != nil {
		notFound(w, r)
		return
	}
	s.toFetch(w, r, do(id))
}

func (s *server) fetchReload(w http.ResponseWriter, r *http.Request) {
	s.fetch.Reload()
	s.toFetch(w, r, nil)
}

// fetchPlugin does what a button of a plugin asks for.
func (s *server) fetchPlugin(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch r.PathValue("was") {
	case "hoch":
		s.toFetch(w, r, s.fetch.Move(name, fetch.Up))
	case "runter":
		s.toFetch(w, r, s.fetch.Move(name, fetch.Down))
	case "an":
		s.toFetch(w, r, s.fetch.Enable(name, fetch.On))
	case "aus":
		s.toFetch(w, r, s.fetch.Enable(name, fetch.Off))
	case "anmelden":
		s.toFetch(w, r, s.fetch.SignIn(name))
	case "vergessen":
		s.toFetch(w, r, s.fetch.Forget(name))
	case "speichern":
		s.saveSettings(w, r, name)
	default:
		notFound(w, r)
	}
}

func (s *server) saveSettings(w http.ResponseWriter, r *http.Request, name string) {
	if !readForm(w, r, settingsLimit) {
		return
	}
	values := map[string]string{}
	for key := range r.PostForm {
		if field, ok := strings.CutPrefix(key, settingField); ok {
			values[field] = r.PostForm.Get(key)
		}
	}
	s.toFetch(w, r, s.fetch.Save(name, values))
}

// fetchReason says why a source or its download did not do.
func fetchReason(lang i18n.Lang, flaw model.Flaw) problemText {
	key := "fetch.why." + string(flaw.Kind)
	var text string
	switch flaw.Kind {
	case model.FlawCount:
		text = i18n.T(lang, key, number(lang, flaw.Number), number(lang, flaw.Expected))
	case model.FlawTwice:
		text = i18n.T(lang, key, number(lang, flaw.Number), flaw.File)
	case model.FlawDamaged:
		text = i18n.T(lang, key, flaw.File, i18n.T(lang, "inbox.damaged."+string(flaw.Damage)))
	case model.FlawEmpty, model.FlawUnreadable, model.FlawOdd, model.FlawHave:
		text = i18n.T(lang, key, flaw.File)
	case model.FlawPlugin, model.FlawHandover:
		return flawSaid(lang, key, flaw)
	default:
		text = i18n.T(lang, key)
	}
	return problemText{Said: byPlugin(flaw.Plugin, text)}
}

// flawSaid is a flaw with words of a plugin or the disk: told if known, else
// folded below the key's text.
func flawSaid(lang i18n.Lang, key string, flaw model.Flaw) problemText {
	// Not kept where it may quote a key of the address.
	if flaw.Text == "" {
		said := i18n.T(lang, "fetch.why.dropped")
		if flaw.Kind == model.FlawHandover {
			said = i18n.T(lang, key) + " " + said
		}
		return problemText{Said: byPlugin(flaw.Plugin, said)}
	}
	p := plainText(lang, flaw.Text)
	p.Said = byPlugin(flaw.Plugin, i18n.T(lang, key)+" "+p.Said)
	return p
}

// byPlugin puts the plugin's name before what is said of it.
func byPlugin(plugin, text string) string {
	if plugin != "" {
		return plugin + ": " + text
	}
	return text
}
