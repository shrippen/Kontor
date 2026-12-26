package web

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/library"
	"kontor/internal/services/lyrics"
)

// The lyrics of the albums picked in the library (L-07): one search for all,
// its sure texts written, and their .txt turned into .lrc, each in one run
// that is taken back as one.
const (
	manyWordsPath = "/auswahl/liedtexte"
	manyWordsStop = "/auswahl/liedtexte/stopp"
	manyWordsSure = "/auswahl/liedtexte/schreiben"
	// pickedPlain lists the plain lyrics of the picked albums alone.
	pickedPlain = "auswahl"
	// sureField has a sure album of the form, "stamp:folder". One field each:
	// Go reads no more than 10,000 of a form.
	sureField = "sicher"
	// sureLimit holds that form for a full library: 7,000 albums with long
	// names of three bytes a letter, each sent as three.
	sureLimit = 8 * manyLimit
)

type manyWordsData struct {
	lyrics.Many
	Page          []model.FoundAlbum
	Count         int // picked
	Sure          int // texts
	Texts         int // sure and unsure
	Before, After string
}

func (s *server) manyWordsPage(w http.ResponseWriter, r *http.Request) {
	picked, err := s.library.Picked()
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(picked) == 0 {
		http.Redirect(w, r, wallPath+"?"+pickParam+"=1", http.StatusSeeOther)
		return
	}

	data := manyWordsData{Count: len(picked)}
	if data.Many, err = s.lyrics.Many(); err != nil {
		s.fail(w, err)
		return
	}
	for _, found := range data.Found {
		data.Sure += found.Sure
		data.Texts += found.Sure + found.Unsure
	}
	page, back, more := turn(r.URL.Query(), pageField, (len(data.Found)+manyRows-1)/manyRows)
	data.Before, data.After = back, more
	data.Page = data.Found[min(page*manyRows, len(data.Found)):min((page+1)*manyRows, len(data.Found))]
	s.render(w, r, "auswahltexte", "lyrics.search", data)
}

func (s *server) searchMany(w http.ResponseWriter, r *http.Request) {
	picked, err := s.library.Picked()
	if err == nil {
		err = s.lyrics.AskSearchMany(picked)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, manyWordsPath, http.StatusSeeOther)
}

func (s *server) stopSearchMany(w http.ResponseWriter, r *http.Request) {
	s.lyrics.StopSearchMany()
	http.Redirect(w, r, manyWordsPath, http.StatusSeeOther)
}

// writeSure writes the sure texts the page counted through the run over many
// albums: one change for each, all taken back at once.
func (s *server) writeSure(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, sureLimit) {
		return
	}
	chosen := map[string]string{} // folder → stamp
	for _, value := range r.PostForm[sureField] {
		stamp, folder, _ := strings.Cut(value, ":")
		chosen[folder] = stamp
	}
	if len(chosen) == 0 {
		http.Redirect(w, r, manyWordsPath, http.StatusSeeOther)
		return
	}

	tasks := make([]library.Task, 0, len(chosen))
	for _, folder := range slices.Sorted(maps.Keys(chosen)) {
		stamp := chosen[folder]
		tasks = append(tasks, library.Task{Folder: folder, Do: func(run int64) error {
			err := s.lyrics.WriteSure(folder, stamp, run)
			if errors.Is(err, lyrics.ErrStale) {
				return library.ErrStale
			}
			return err
		}})
	}
	s.toMany(w, r, s.library.AskTasks(library.ForWords, tasks))
}

// plains lists a page of the plain lyrics of one album, of the picked ones or
// of all.
func (s *server) plains(r *http.Request) (lyrics.Plains, error) {
	params := r.URL.Query()
	page, _ := strconv.Atoi(params.Get(pageField))
	if album := params.Get("album"); album != "" {
		return s.lyrics.Plains(page, album)
	}
	if !params.Has(pickedPlain) {
		return s.lyrics.Plains(page)
	}
	picked, err := s.library.Picked()
	if err != nil || len(picked) == 0 {
		return lyrics.Plains{}, err
	}
	return s.lyrics.Plains(page, picked...)
}

// convertPlain writes what is ticked through the run over many albums: one
// change for each, all taken back at once.
func (s *server) convertPlain(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, plainLimit*4) {
		return
	}
	chosen := ticked(r.PostForm)
	if len(chosen) == 0 {
		query := r.URL.Query()
		query.Set(noneKey, "")
		http.Redirect(w, r, plainPath+"?"+query.Encode(), http.StatusSeeOther)
		return
	}

	tasks := make([]library.Task, 0, len(chosen))
	for _, folder := range slices.Sorted(maps.Keys(chosen)) {
		stamp := chosen[folder]
		tasks = append(tasks, library.Task{Folder: folder, Do: func(run int64) error {
			err := s.lyrics.Convert(folder, stamp, run)
			if errors.Is(err, lyrics.ErrStale) {
				return library.ErrStale // the run says "changed since"
			}
			return err
		}})
	}
	s.toMany(w, r, s.library.AskTasks(library.ForWords, tasks))
}
