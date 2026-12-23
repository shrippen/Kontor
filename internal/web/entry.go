package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/waiting"
)

// The page that prepares the entry of an album at MusicBrainz (H-01 to H-09).
const (
	entryPath = "/eingang/eintragen"
	// entryLimit holds the form of a box with some thousand tracks.
	entryLimit = 2 << 20

	folderField    = "folder"
	secondaryField = "zusatzart"
)

func (s *server) entryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+entryPath, s.entryPage)
	mux.HandleFunc("POST "+entryPath, s.openEntry)
	mux.HandleFunc("POST "+entryPath+"/lesen", s.readEntry)
	mux.HandleFunc("POST "+entryPath+"/speichern", s.saveEntry)
	mux.HandleFunc("POST "+entryPath+"/behalten", s.keepEntry)
}

type entryData struct {
	waiting.Page
	Kinds   []string
	Boxes   []kindBox
	Formats []string
	Seed    []model.SeedField
	FormURL string
	Entered string // the ID MusicBrainz led back with, or ""
}

func (s *server) entryPage(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderField)
	page, err := s.waiting.Page(folder)
	if err != nil {
		s.fail(w, err)
		return
	}

	data := entryData{Page: page, Kinds: waiting.Kinds, Formats: waiting.Formats, FormURL: waiting.FormURL, Entered: waiting.Entered(r.URL.Query())}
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
