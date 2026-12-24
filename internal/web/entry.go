package web

import (
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/waiting"
)

// The pages that prepare the entry of an album at MusicBrainz (H-01 to H-09).
const (
	entryPath = "/eingang/eintragen"
	vgmdbPath = entryPath + "/vgmdb"
	// entryLimit holds the form of a box with some thousand tracks.
	entryLimit = 2 << 20

	folderField    = "folder"
	secondaryField = "zusatzart"
	// takeField comes before the name of a field: "aus.title" is the source.
	takeField = "aus."
)

func (s *server) entryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+entryPath, s.entryPage)
	mux.HandleFunc("POST "+entryPath, s.openEntry)
	mux.HandleFunc("POST "+entryPath+"/lesen", s.readEntry)
	mux.HandleFunc("POST "+entryPath+"/speichern", s.saveEntry)
	mux.HandleFunc("POST "+entryPath+"/behalten", s.keepEntry)
	mux.HandleFunc("POST "+entryPath+"/discogs", s.askDiscogs)
	mux.HandleFunc("POST "+entryPath+"/uebernehmen", s.takeSources)
	mux.HandleFunc("POST "+entryPath+"/vergessen", s.forgetSource)
	mux.HandleFunc("GET "+vgmdbPath, s.vgmdbPage)
	mux.HandleFunc("POST "+vgmdbPath, s.addVGMdb)
}

type entryData struct {
	waiting.Page
	Kinds   []string
	Boxes   []kindBox
	Formats []string
	Seed    []model.SeedField
	FormURL string
	Entered string // the ID MusicBrainz led back with, or ""
	Places  []placeRow
	Tracks  int // of the files
}

// entryStep is a step of the way to an entry.
type entryStep struct {
	Text, Link string
	Count      int // 0: none is shown
	State      stepState
}

type stepState string

const (
	stepDone  stepState = "done"
	stepNow   stepState = "now"
	stepAhead stepState = ""
)

// Steps are the way through the page. With other sources it goes on to what
// they see otherwise, then to sending; what is lacking stands with the second.
// A changed folder is answered at the last, where the warning is.
func (d entryData) Steps() []entryStep {
	steps := []entryStep{{Text: "entry.step.sources", Link: "#quellen"}, {Text: "entry.step.choices", Link: "#abweichungen", Count: len(d.Choices)}, {Text: "entry.step.send", Link: "#absenden"}}
	if len(d.Places) > 0 {
		steps[0].State = stepDone
	}
	switch {
	case d.Stale:
		steps[2].State = stepNow
	case len(d.Choices) > 0 || len(d.Seed) == 0:
		steps[1].State = stepNow
	case len(d.Places) > 0:
		steps[1].State, steps[2].State = stepDone, stepNow
	default:
		steps[0].State = stepNow
	}
	return steps
}

// placeRow is a place that was read; its languages share one row.
type placeRow struct {
	Name, Address string
	Tracks        int
}

func placesOf(sources []model.DraftSource) []placeRow {
	var out []placeRow
	for _, source := range sources {
		if len(out) == 0 || out[len(out)-1].Name != source.Place {
			out = append(out, placeRow{Name: source.Place, Address: source.Address})
		}
		row := &out[len(out)-1]
		row.Tracks = max(row.Tracks, tracksOf(source.Draft))
	}
	return out
}

func tracksOf(d model.Draft) int {
	n := 0
	for _, disc := range d.Discs {
		n += len(disc.Tracks)
	}
	return n
}

func (s *server) entryPage(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderField)
	page, err := s.waiting.Page(folder)
	if err != nil {
		s.fail(w, err)
		return
	}

	data := entryData{Page: page, Kinds: waiting.Kinds, Formats: waiting.Formats, FormURL: waiting.FormURL, Entered: waiting.Entered(r.URL.Query()),
		Places: placesOf(page.Sources), Tracks: tracksOf(page.Draft)}
	for _, kind := range waiting.Secondary {
		data.Boxes = append(data.Boxes, kindBox{Kind: kind, On: slices.Contains(page.Secondary, kind)})
	}
	if page.Ready {
		data.Seed = page.Seed(origin(r) + entryAt(folder))
	}
	s.render(w, r, "eintragen", "entry.title", data)
}

// origin is the address of Kontor as the browser knows it.
func origin(r *http.Request) string {
	if secure(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func entryAt(folder string) string {
	return entryPath + "?" + url.Values{folderField: {folder}}.Encode()
}

// openEntry comes from the inbox and has the files read the first time.
func (s *server) openEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.Open(folder))
}

func (s *server) readEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.AskRead(folder))
}

// keepEntry says that the draft fits the changed files of its folder.
func (s *server) keepEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.Keep(folder))
}

func (s *server) toEntry(w http.ResponseWriter, r *http.Request, folder string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, entryAt(folder), http.StatusSeeOther)
}

func (s *server) saveEntry(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, entryLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	folder := r.PostForm.Get(folderField)
	s.toEntry(w, r, folder, s.waiting.Save(folder, draftOf(r.PostForm)))
}

// draftOf reads the form: "0.titel" is the title of the first disc,
// "0.3.titel" that of its fourth track.
func draftOf(form url.Values) model.Draft {
	value := func(name string) string { return strings.TrimSpace(form.Get(name)) }
	d := model.Draft{
		Title: value("titel"), Artist: value("kuenstler"), Comment: value("zusatz"), Kind: value("art"), Secondary: form[secondaryField],
		Date: value("datum"), Country: value("land"), Barcode: value("barcode"), Label: value("label"), CatalogNumber: value("katalog"),
	}
	for i := 0; form.Has(fmt.Sprintf("%d.titel", i)); i++ {
		disc := model.DraftDisc{Title: value(fmt.Sprintf("%d.titel", i)), Format: value(fmt.Sprintf("%d.format", i))}
		for j := 0; form.Has(fmt.Sprintf("%d.%d.titel", i, j)); j++ {
			at := fmt.Sprintf("%d.%d.", i, j)
			disc.Tracks = append(disc.Tracks, model.DraftTrack{Number: value(at + "nummer"), Title: value(at + "titel"), Artist: value(at + "kuenstler")})
		}
		d.Discs = append(d.Discs, disc)
	}
	return d
}

func (s *server) askDiscogs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.AskDiscogs(folder, r.PostFormValue("adresse")))
}

func (s *server) takeSources(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	from := map[waiting.Field]string{}
	for name := range r.PostForm {
		if field, ok := strings.CutPrefix(name, takeField); ok {
			from[waiting.Field(field)] = r.PostForm.Get(name)
		}
	}
	s.toEntry(w, r, folder, s.waiting.Take(folder, from))
}

func (s *server) forgetSource(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, formLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.Forget(folder, r.PostFormValue("ort")))
}

// bookmarklet is a function that reads VGMdb's page and opens Kontor's.
//
//go:embed static/lesezeichen.js
var bookmarklet string

type vgmdbData struct {
	Folders     []string // with a draft
	Bookmarklet template.URL
}

// vgmdbPage offers the bookmarklet, and takes what it brings: that stands
// behind the "#" of the address, so only the owner's click sends it on.
func (s *server) vgmdbPage(w http.ResponseWriter, r *http.Request) {
	folders, err := s.waiting.Drafts()
	if err != nil {
		s.fail(w, err)
		return
	}
	call := fmt.Sprintf("(%s)(%q)", strings.TrimSpace(bookmarklet), origin(r)+vgmdbPath)
	s.render(w, r, "vgmdb", "vgmdb.title", vgmdbData{Folders: folders, Bookmarklet: template.URL("javascript:" + url.PathEscape(call))})
}

func (s *server) addVGMdb(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, entryLimit)
	folder := r.PostFormValue(folderField)
	s.toEntry(w, r, folder, s.waiting.AddVGMdb(folder, r.PostFormValue("daten")))
}
