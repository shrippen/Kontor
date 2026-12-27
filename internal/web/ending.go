package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"kontor/internal/services/library"
)

// endingPath is the page that corrects the endings of one album (#288).
const endingPath = "/wartung/endungen"

type endingData struct {
	Folder string
	library.Ending
	Taken string // the name in the way, "" for another failure or none
}

// endingURL is the page of an album.
func endingURL(folder string) string {
	return endingPath + "?" + url.Values{"album": {folder}}.Encode()
}

func (s *server) endingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+endingPath, s.endingPage)
	mux.HandleFunc("POST "+endingPath, s.askEnding)
	mux.HandleFunc("POST "+endingPath+"/schreiben", s.writeEnding)
}

func (s *server) endingPage(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get("album")
	ending, err := s.library.Ending(folder)
	if err != nil {
		s.fail(w, err)
		return
	}
	data := endingData{Folder: folder, Ending: ending}
	if taken := new(library.NameTaken); errors.As(ending.Failed, &taken) {
		data.Taken = taken.Name
	}
	s.render(w, r, "endungen", "ending.title", data)
}

// askEnding queues the preview.
func (s *server) askEnding(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := r.PostFormValue("album")
	s.toEnding(w, r, folder, s.library.AskRename(folder))
}

// writeEnding queues renaming as the preview showed.
func (s *server) writeEnding(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := r.PostFormValue("album")
	id, _ := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	err := s.library.AskRenameWrite(folder, id)
	if errors.Is(err, library.ErrNoEdit) {
		err = nil // done by a first click, or outdated: the page shows where it stands
	}
	s.toEnding(w, r, folder, err)
}

func (s *server) toEnding(w http.ResponseWriter, r *http.Request, folder string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, endingURL(folder), http.StatusSeeOther)
}
