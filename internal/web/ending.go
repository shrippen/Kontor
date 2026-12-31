package web

import (
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

// endingPath is the page that corrects the endings of one album (#288).
const endingPath = "/wartung/endungen"

type endingData struct {
	Folder string
	library.Ending
	Taken string // the name in the way, "" for another failure or none
	Long  string // the file whose new name is too long, or ""
	Some  bool   // a file can be renamed
	Care  *careNext
}

// wrongEnding says whether writing was refused for a wrong ending.
func wrongEnding(err error) bool { return errors.Is(err, change.ErrEnding) }

// keptText says why nothing is written into a file that keeps its name.
func keptText(lang i18n.Lang, m model.Misnamed) string {
	key := "edit.kept.unread"
	if m.Format.Hidden() {
		key = "edit.kept.hidden"
	}
	return i18n.T(lang, key, m.File, path.Ext(m.File), m.Format.Label())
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
	ending, err := s.Library.Ending(folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := endingData{Folder: folder, Ending: ending}
	if taken := new(library.NameTaken); errors.As(ending.Failed, &taken) {
		data.Taken = taken.Name
	}
	if long := new(library.NameLong); errors.As(ending.Failed, &long) {
		data.Long = long.Name
	}
	data.Some = slices.ContainsFunc(ending.Files, func(f model.Misnamed) bool { return f.Format.Renamable() })
	if !ending.Waiting {
		if data.Care, err = s.nextCare(folder, left(len(ending.Files), model.HintEnding), model.HintEnding); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "endungen", "ending.title", data)
}

// askEnding queues the preview.
func (s *server) askEnding(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := r.PostFormValue("album")
	s.toEnding(w, r, folder, s.Library.AskRename(folder))
}

// writeEnding queues renaming as the preview showed.
func (s *server) writeEnding(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := r.PostFormValue("album")
	id, _ := strconv.ParseInt(r.PostFormValue(changeField), 10, 64)
	err := s.Library.AskRenameWrite(folder, id)
	if errors.Is(err, library.ErrNoEdit) {
		err = nil // done by a first click, or outdated: the page shows where it stands
	}
	s.toEnding(w, r, folder, err)
}

func (s *server) toEnding(w http.ResponseWriter, r *http.Request, folder string, err error) {
	s.goOn(w, r, endingURL(folder), err)
}
