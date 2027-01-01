package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/auth"
	"kontor/internal/services/setup"
	"kontor/internal/settings"
)

// The pages of the settings. What is changed there is gathered, whatever the
// page, and saved at once, as Kontor starts anew for it.
const (
	setupPath   = "/einstellungen"
	setupSave   = setupPath + "/speichern"
	setupDrop   = setupPath + "/verwerfen"
	setupKeys   = setupPath + "/schluessel"
	setupNew    = setupPath + "/bibliothek"
	setupGone   = setupPath + "/bibliothek-entfernen"
	setupKnown  = setupPath + "/gelesen"
	setupStart  = setupPath + "/start"
	fieldPrefix = "f."
	shownPrefix = "v." // before the name of a field: what the page showed
	setupLimit  = 1 << 16

	topicPaths   = "pfade"
	topicTags    = "tagregeln"
	topicArtists = "kuenstlernamen"
)

// setupTopics are the pages in the order of their list.
var setupTopics = []string{string(settings.TopicFolders), topicPaths, string(settings.TopicImport), topicTags, topicArtists,
	string(settings.TopicBooks), string(settings.TopicServices), topicPlugins, string(settings.TopicRuns), string(settings.TopicAccess)}

// topicOf are the pages of the settings with a template of their own.
var topicOf = map[string]string{"regeln": topicPaths, "tagregeln": topicTags, "namen": topicArtists,
	"buchregeln": string(settings.TopicBooks), "plugins": topicPlugins}

func (s *server) setupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+setupPath, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, setupPath+"/"+setupTopics[0], http.StatusSeeOther)
	})
	mux.HandleFunc("GET "+setupPath+"/{topic}", s.setupPage)
	mux.HandleFunc("POST "+setupPath+"/{topic}", s.stageFields)
	mux.HandleFunc("GET "+setupSave, s.setupSavePage)
	mux.HandleFunc("POST "+setupSave, s.saveSetup)
	mux.HandleFunc("POST "+setupDrop, s.dropSetup)
	mux.HandleFunc("POST "+setupKeys, s.stageKey)
	mux.HandleFunc("POST "+setupNew, s.addLibrary)
	mux.HandleFunc("POST "+setupGone, s.removeLibrary)
	mux.HandleFunc("POST "+setupKnown, s.forgetTakenBack)
	mux.HandleFunc("GET "+setupStart, s.started)
	mux.HandleFunc("GET "+bookRulesPath, s.bookRulesPage)
	mux.HandleFunc("POST "+bookRulesPath, s.stageBookRules)

	// Where these pages were before; bookmarks still lead there.
	for old, topic := range map[string]string{"regeln": topicPaths, "tagregeln": topicTags, "kuenstlernamen": topicArtists} {
		mux.Handle("GET /wartung/"+old, http.RedirectHandler(setupPath+"/"+topic, http.StatusMovedPermanently))
	}
}

// setupField is a setting as the page shows it.
type setupField struct {
	settings.Field
	Value   string
	Shown   string // what the draft holds; Value may be what was sent
	Label   string // key of its text; those of each library of books are the same
	Changed bool   // in the draft
	Wrong   bool   // the values sent do not work because of it
}

// On says whether a switch is on.
func (f setupField) On() bool { return f.Value == "true" }

// Name is that of its entry in the form.
func (f setupField) Name() string { return fieldPrefix + f.Path }

// ShownName is that of what the form showed.
func (f setupField) ShownName() string { return shownPrefix + f.Path }

// shelf is a library of audiobooks with its fields.
type setupShelf struct {
	Number int
	Name   string
	Fields []setupField
}

type setupData struct {
	Fields   []setupField
	Shelves  []setupShelf
	New      map[string]string // what was entered for a new library that does not work
	Keys     []setup.Key
	CanKeep  bool            // keys can be stored
	Wrong    string          // why what was sent does not work
	Said     problemText     // Wrong in words
	Blamed   []string        // the paths of the settings it is about
	NewWrong map[string]bool // its entries that are at fault: "name"
	Trouble  string          // key of a text that says it, or ""
	Plan     setup.Plan
	Status   int    // of the answer, if it is not told by Wrong or Trouble
	Why      string // the last saved settings were taken back
}

func (s *server) setupPage(w http.ResponseWriter, r *http.Request) {
	s.showSetup(w, r, r.PathValue("topic"), nil, setupData{})
}

// topicFields are the settings of a page, those of the libraries of books apart.
func topicFields(topic string, set settings.Settings) (out []settings.Field) {
	for _, field := range settings.Fields() {
		if string(field.Topic) == topic {
			out = append(out, field)
		}
	}
	if topic == string(settings.TopicBooks) {
		for i := range set.Libraries {
			out = append(out, settings.BookFields(i)...)
		}
	}
	return out
}

// labelOf is the key of a field's text: "libraries.2.trash" is
// "setup.f.libraries.trash".
func labelOf(path string) string {
	parts := strings.Split(path, ".")
	if parts[0] == settings.LibrariesKey {
		parts = []string{parts[0], parts[len(parts)-1]}
	}
	return "setup.f." + strings.Join(parts, ".")
}

// showSetup shows a page of the settings with the draft; values are what was
// sent and did not work.
func (s *server) showSetup(w http.ResponseWriter, r *http.Request, topic string, values map[string]string, data setupData) {
	if !slices.Contains(setupTopics, topic) {
		notFound(w, r)
		return
	}
	set, dropped, err := s.Setup.Fitted()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if dropped {
		data.Trouble = "setup.dropped"
	}
	plan, err := s.Setup.Plan()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	data.Plan, data.Why = plan, s.Setup.TakenBack()
	changed := map[string]bool{}
	for _, change := range plan.Changes {
		changed[change.Path] = true
	}
	for _, field := range topicFields(topic, set) {
		now := set.Value(field.Path)
		shown := setupField{Field: field, Value: now, Shown: now, Label: labelOf(field.Path), Changed: changed[field.Path]}
		if value, sent := values[field.Path]; sent {
			shown.Value = value
		}
		shown.Wrong = slices.Contains(data.Blamed, field.Path)
		data.Fields = append(data.Fields, shown)
	}
	if topic == string(settings.TopicBooks) {
		data.Shelves, data.Fields = shelvesOf(set, data.Fields), nil
	}
	data.Keys, data.CanKeep = s.keysOf(topic), s.Setup.CanKeep()
	if data.New != nil {
		data.NewWrong = newBlamed(len(set.Libraries), data.Blamed)
	}

	status := http.StatusOK
	if data.Wrong != "" || data.Trouble != "" {
		status = cmp.Or(data.Status, http.StatusBadRequest)
	}
	s.show(w, r, status, view{Page: "einstellungen", Title: "setup.title", Topic: topic, Data: data, Scan: s.Library.Progress()})
}

// keysOf are the keys of a page.
func (s *server) keysOf(topic string) (out []setup.Key) {
	for _, key := range s.Setup.KeyList() {
		page := settings.TopicServices
		if key.Name == s.SignInKey {
			page = settings.TopicAccess
		}
		if string(page) == topic {
			out = append(out, key)
		}
	}
	return out
}

// newBlamed are the entries for a new library, by their names, that an error is
// about: "name" for "libraries.1.name" if the new one has number 1.
func newBlamed(number int, blamed []string) map[string]bool {
	out := map[string]bool{}
	for _, field := range settings.BookFields(number) {
		name := field.Path[strings.LastIndex(field.Path, ".")+1:]
		out[name] = slices.Contains(blamed, field.Path)
	}
	return out
}

// refused takes in why what was sent does not work. An error of the settings
// names its sentence and fields itself; others are known by their words.
func (d *setupData) refused(lang i18n.Lang, err error) {
	d.Wrong = reasonOf(err, setup.ErrRefused)
	var fault *settings.Fault
	if !errors.As(err, &fault) {
		d.Said = plainText(lang, d.Wrong)
		return
	}
	d.Said = problemText{Said: i18n.T(lang, "problem.set."+string(fault.Kind)), Original: d.Wrong}
	d.Blamed = fault.Fields
}

func shelvesOf(set settings.Settings, fields []setupField) (out []setupShelf) {
	each := len(settings.BookFields(0))
	for i, library := range set.Libraries {
		out = append(out, setupShelf{Number: i, Name: library.Name, Fields: fields[i*each : (i+1)*each]})
	}
	return out
}

// stageFields takes the fields of a page into the draft.
func (s *server) stageFields(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, setupLimit) {
		return
	}
	topic := r.PathValue("topic")
	if !slices.Contains(setupTopics, topic) {
		notFound(w, r)
		return
	}
	set, dropped, err := s.Setup.Fitted()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// A switch that is off sends only the "false" before its box.
	values, shown := map[string]string{}, map[string]string{}
	for name, sent := range r.PostForm {
		if path, ok := strings.CutPrefix(name, shownPrefix); ok {
			shown[path] = sent[0]
		}
		if path, ok := strings.CutPrefix(name, fieldPrefix); ok {
			values[path] = sent[len(sent)-1]
		}
	}
	if dropped {
		s.showSetup(w, r, topic, values, setupData{Trouble: "setup.dropped", Status: http.StatusConflict})
		return
	}
	err = s.Setup.Stage(topicFields(topic, set), values, shown)
	s.staged(w, r, topic, values, setupData{}, err)
}

// staged leads back to the page after a change of the draft, or says what was
// wrong with it.
func (s *server) staged(w http.ResponseWriter, r *http.Request, topic string, values map[string]string, data setupData, err error) {
	switch {
	case err == nil:
		http.Redirect(w, r, setupPath+"/"+topic, http.StatusSeeOther)
		return
	case errors.Is(err, setup.ErrRefused):
		data.refused(langOf(r), err)
	case errors.Is(err, setup.ErrBadKey):
		data.Trouble = "setup.key.bad"
	case errors.Is(err, setup.ErrNoKey):
		data.Trouble = "setup.key.nokey"
	case errors.Is(err, setup.ErrOutdated):
		// The numbers of the libraries are others: what was sent fits none.
		data.Trouble, data.Status, values = "setup.outdated", http.StatusConflict, nil
	default:
		s.fail(w, r, err)
		return
	}
	s.showSetup(w, r, topic, values, data)
}

func (s *server) stageKey(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, setupLimit) {
		return
	}
	name, topic := r.PostForm.Get("name"), string(settings.TopicServices)
	if name == s.SignInKey {
		topic = string(settings.TopicAccess)
	}
	value := r.PostForm.Get("wert")
	// An empty entry is no wish to remove the key; that has its button.
	if value == "" && !r.PostForm.Has("weg") {
		http.Redirect(w, r, setupPath+"/"+topic, http.StatusSeeOther)
		return
	}
	if r.PostForm.Has("weg") {
		value = ""
	}
	s.staged(w, r, topic, nil, setupData{}, s.Setup.StageKey(name, value))
}

func (s *server) addLibrary(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, setupLimit) {
		return
	}
	entered := map[string]string{"name": r.PostForm.Get("name"), "library": r.PostForm.Get("library"), "trash": r.PostForm.Get("trash")}
	err := s.Setup.AddLibrary(entered["name"], entered["library"], entered["trash"])
	s.staged(w, r, string(settings.TopicBooks), nil, setupData{New: entered}, err)
}

func (s *server) removeLibrary(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	number, err := strconv.Atoi(r.PostForm.Get("nummer"))
	if err != nil {
		number = -1 // there is none
	}
	s.staged(w, r, string(settings.TopicBooks), nil, setupData{}, s.Setup.RemoveLibrary(number, r.PostForm.Get("name")))
}

// dropSetup takes one change out of the draft, or all.
func (s *server) dropSetup(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	key := r.PostForm.Get("was")
	if key == "" {
		s.Setup.DropAll()
		http.Redirect(w, r, setupPath, http.StatusSeeOther)
		return
	}
	err := s.Setup.Drop(key)
	if errors.Is(err, setup.ErrRefused) {
		s.showSave(w, r, http.StatusBadRequest, "setup.drop.held")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, setupSave, http.StatusSeeOther)
}

func (s *server) forgetTakenBack(w http.ResponseWriter, r *http.Request) {
	if err := s.Setup.Forget(); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, setupPath, http.StatusSeeOther)
}

// setupSaveData is the page before the restart.
type setupSaveData struct {
	Plan    setup.Plan
	Trouble string // key of a text
}

func (s *server) setupSavePage(w http.ResponseWriter, r *http.Request) {
	s.showSave(w, r, http.StatusOK, "")
}

func (s *server) showSave(w http.ResponseWriter, r *http.Request, status int, trouble string) {
	_, dropped, err := s.Setup.Fitted()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if dropped {
		status, trouble = http.StatusConflict, "setup.dropped"
	}
	plan, err := s.Setup.Plan()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.show(w, r, status, view{Page: "neustart", Title: "setup.save.title", Topic: "speichern", Data: setupSaveData{plan, trouble}, Scan: s.Library.Progress()})
}

// saveSetup saves the draft the page showed; then Kontor starts anew.
func (s *server) saveSetup(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	stamp, err := strconv.Atoi(r.PostForm.Get(stampField))
	if err != nil {
		stamp = -1 // no draft has it
	}
	if _, dropped, err := s.Setup.Fitted(); err != nil {
		s.fail(w, r, err)
		return
	} else if dropped {
		s.showSave(w, r, http.StatusConflict, "setup.dropped")
		return
	}
	err = s.Setup.Save(stamp, func() error { return s.Auth.Confirm(s.sender(r), r.PostForm.Get("passwort")) })
	switch {
	case errors.Is(err, auth.ErrWrong):
		s.showSave(w, r, http.StatusUnauthorized, "signin.wrong")
	case errors.Is(err, auth.ErrThrottled):
		s.showSave(w, r, http.StatusTooManyRequests, "signin.throttled")
	case errors.Is(err, auth.ErrNoPassword):
		s.showSave(w, r, http.StatusUnauthorized, "signin.none")
	case errors.Is(err, setup.ErrOutdated):
		s.showSave(w, r, http.StatusConflict, "setup.save.stale")
	case err != nil:
		s.fail(w, r, err)
	default:
		s.show(w, r, http.StatusOK, view{Page: "neustart", Title: "setup.again.title", Topic: "speichern", Data: setupAgain{s.boot}, Scan: s.Library.Progress()})
	}
}

// setupAgain is the page that waits for the restart.
type setupAgain struct{ Boot string }

// started tells which start of Kontor answers: the page that waits for the
// next one asks.
func (s *server) started(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]string{"boot": s.boot})
}

// SetupTabs is the list of the pages of the settings.
func (v view) SetupTabs() (out []menuItem) {
	at := v.Topic
	if own, ok := topicOf[v.Page]; ok {
		at = own
	}
	for _, topic := range setupTopics {
		tab := menuItem{Text: "setup.t." + topic, Link: setupPath + "/" + topic, On: topic == at}
		if topic == topicPlugins {
			tab.Count = v.NewPlugins
		}
		out = append(out, tab)
	}
	return out
}

// GearCount is the number beside the gear: what waits behind it.
func (v view) GearCount() int { return v.Drafts + v.NewPlugins }

// Again says whether the page waits for a restart.
func (v view) Again() bool {
	_, again := v.Data.(setupAgain)
	return again
}

// setupChoice is a value of a list as it is offered: the countries of Audible as
// they are, others in words.
func setupChoice(lang i18n.Lang, label, value string) string {
	if label == labelOf("libraries.0.audible") {
		return strings.ToUpper(value)
	}
	if value == "" {
		value = "none"
	}
	return i18n.T(lang, "setup.c."+value)
}

// setupWhat names what a change is about.
func setupWhat(lang i18n.Lang, c setup.Change) string {
	switch c.What {
	case setup.WhatField:
		return i18n.T(lang, labelOf(c.Path))
	case setup.WhatKey, setup.WhatKeyGone:
		return i18n.T(lang, "setup.key."+c.Path)
	case setup.WhatLibrary:
		return i18n.T(lang, "setup.books.library")
	}
	name := i18n.T(lang, "setup.rules."+c.Path)
	if c.Now != "" {
		name += ": " + c.Now
	}
	return name
}

// setupSaid is a value of a change in words.
func setupSaid(lang i18n.Lang, c setup.Change, value string) string {
	switch value {
	case "":
		return "–"
	case "true", "false", string(settings.DateEarliest), string(settings.DateLatest), string(model.ReportDaily), string(model.ReportWeekly):
		return i18n.T(lang, "setup.c."+value)
	}
	return value
}
