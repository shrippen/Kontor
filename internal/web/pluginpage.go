package web

import (
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"

	"kontor/internal/services/fetch"
	"kontor/internal/services/supply"
)

// The page of the plugins among the settings: where they come from, which are
// there, and their accounts. What it changes holds at once, without a restart.
const (
	topicPlugins = "plugins"

	pluginsPath   = setupPath + "/" + topicPlugins
	pluginsSource = pluginsPath + "/quelle"
	pluginsLeave  = pluginsPath + "/quelle-entfernen"
	pluginsLook   = pluginsPath + "/suchen"
	pluginsPut    = pluginsPath + "/einspielen"
	pluginsBack   = pluginsPath + "/zurueckholen"
	pluginsSignIn = pluginsPath + "/anmelden"
	pluginsReturn = pluginsPath + "/zurueck"
	pluginsReload = pluginsPath + "/neu-laden"
	pluginsOne    = pluginsPath + "/plugin"

	// settingsLimit holds the settings of one plugin, a long secret included.
	settingsLimit = 64 << 10
	// settingField starts the name of a plugin's field in the form.
	settingField = "f."
)

func (s *server) pluginRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+pluginsPath, func(w http.ResponseWriter, r *http.Request) {
		s.showPlugins(w, r, http.StatusOK, pluginsData{})
	})
	mux.HandleFunc("GET "+pluginsPath+"/stand", s.pluginsState)
	mux.HandleFunc("POST "+pluginsSource, s.saveSource)
	mux.HandleFunc("POST "+pluginsLeave, func(w http.ResponseWriter, r *http.Request) {
		s.goOn(w, r, pluginsPath, s.Supply.Forget())
	})
	mux.HandleFunc("POST "+pluginsLook, func(w http.ResponseWriter, r *http.Request) {
		s.goOn(w, r, pluginsPath, s.Supply.AskNow())
	})
	mux.HandleFunc("POST "+pluginsPut, s.onePlugin(s.Supply.Install))
	mux.HandleFunc("POST "+pluginsBack, s.onePlugin(s.Supply.Back))
	mux.HandleFunc("GET "+pluginsSignIn, s.sourceSignIn)
	mux.HandleFunc("GET "+pluginsReturn, s.sourceReturn)

	mux.HandleFunc("POST "+pluginsReload, func(w http.ResponseWriter, r *http.Request) {
		s.Fetch.Reload()
		s.goOn(w, r, pluginsPath, nil)
	})
	mux.HandleFunc("POST "+pluginsOne+"/{name}/{was}", s.fetchPlugin)
}

type pluginsData struct {
	Fetch  fetch.View
	Supply supply.View
	Form   supply.Source // the form of the source: what is stored, or was sent
	Back   string        // the address the Git server sends back to
	Wrong  string        // why the source sent does not work
	Word   string        // key of a text on the password
	Stamp  string
}

// Kinds and Hows are the choices of the form.
func (pluginsData) Kinds() []supply.Kind { return supply.Kinds }
func (pluginsData) Hows() []supply.How   { return supply.Hows }

// Busy says whether the page may change by itself.
func (d pluginsData) Busy() bool {
	return d.Fetch.Loading || d.Supply.Looking || d.Supply.Job.Busy() || d.signing()
}

func (d pluginsData) signing() bool {
	for _, p := range d.Fetch.Plugins {
		if p.Login.State == fetch.LoginRunning {
			return true
		}
	}
	return false
}

func (s *server) showPlugins(w http.ResponseWriter, r *http.Request, status int, data pluginsData) {
	got, err := s.Supply.View()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if data.Fetch, err = s.Fetch.View(); err != nil {
		s.fail(w, r, err)
		return
	}
	data.Supply, data.Back, data.Stamp = got, origin(r)+pluginsReturn, pluginsStamp(data.Fetch.Stamp, got)
	if status == http.StatusOK {
		data.Form = got.Source
	}
	s.show(w, r, status, view{Page: "plugins", Title: "plugins.title", Data: data, Scan: s.Library.Progress()})
}

// pluginsStamp changes when the page would look different.
func pluginsStamp(fetched string, view supply.View) string {
	sum := fnv.New64a()
	fmt.Fprint(sum, fetched, view.Job, view.Looking, view.Looked, view.Failed, view.SignedIn, len(view.Offers))
	return fmt.Sprintf("%x", sum.Sum64())
}

func (s *server) pluginsState(w http.ResponseWriter, r *http.Request) {
	fetched, _, err := s.Fetch.Running()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	view, err := s.Supply.View()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	apiAnswer(w, http.StatusOK, struct {
		Stamp string `json:"stamp"`
	}{pluginsStamp(fetched, view)})
}

// saveSource names the repository. It asks for the password: programs come
// from there, and it gets the access.
func (s *server) saveSource(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, settingsLimit) {
		return
	}
	value := func(key string) string { return strings.TrimSpace(r.PostForm.Get(key)) }
	source := supply.Source{Kind: supply.Kind(value("art")), Address: value("adresse"), How: supply.How(value("anmeldung")),
		Token: value("token"), ClientID: value("client"), Secret: value("geheimnis")}
	again := source
	again.Token, again.Secret = "", ""

	err := s.Auth.Confirm(s.sender(r), r.PostForm.Get("passwort"))
	if status, word, ok := unconfirmed(err); ok {
		s.showPlugins(w, r, status, pluginsData{Form: again, Word: word})
		return
	}
	if err == nil {
		err = s.Supply.Save(source)
	}
	if errors.Is(err, supply.ErrAddress) || errors.Is(err, supply.ErrNoClient) {
		s.showPlugins(w, r, http.StatusBadRequest, pluginsData{Form: again, Wrong: err.Error()})
		return
	}
	// With an access to be given first there is nothing to ask for yet.
	if err == nil && source.How != supply.SignIn {
		err = s.Supply.AskNow()
	}
	s.goOn(w, r, pluginsPath, err)
}

// onePlugin is a button for the plugin the form names.
func (s *server) onePlugin(do func(name string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if readForm(w, r, formLimit) {
			s.goOn(w, r, pluginsPath, do(r.PostForm.Get("name")))
		}
	}
}

// fetchPlugin does what a button of a plugin asks for.
func (s *server) fetchPlugin(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch r.PathValue("was") {
	case "hoch":
		s.goOn(w, r, pluginsPath, s.Fetch.Move(name, fetch.Up))
	case "runter":
		s.goOn(w, r, pluginsPath, s.Fetch.Move(name, fetch.Down))
	case "an":
		s.goOn(w, r, pluginsPath, s.Fetch.Enable(name, fetch.On))
	case "aus":
		s.goOn(w, r, pluginsPath, s.Fetch.Enable(name, fetch.Off))
	case "anmelden":
		s.goOn(w, r, pluginsPath, s.Fetch.SignIn(name))
	case "vergessen":
		s.goOn(w, r, pluginsPath, s.Fetch.Forget(name))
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
	s.goOn(w, r, pluginsPath, s.Fetch.Save(name, values))
}

// sourceSignIn sends the browser to the Git server. It is a link, not a form:
// the Content-Security-Policy keeps forms from being led elsewhere.
func (s *server) sourceSignIn(w http.ResponseWriter, r *http.Request) {
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" {
		refuse(w, r, http.StatusForbidden, errors.New(http.StatusText(http.StatusForbidden)))
		return
	}
	address, err := s.Supply.Begin(origin(r) + pluginsReturn)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, address, http.StatusSeeOther)
}

// sourceReturn takes what the Git server sent back.
func (s *server) sourceReturn(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	err := s.Supply.End(r.Context(), q.Get("state"), q.Get("code"))
	if err == nil {
		err = s.Supply.AskNow()
	}
	s.goOn(w, r, pluginsPath, err)
}
