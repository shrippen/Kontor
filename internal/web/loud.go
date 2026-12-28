package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"kontor/internal/services/library"
)

// The page of a run over the loudness of albums (Z-04).
const loudPath = "/wartung/lautheit"

// allAlbums in a form asks for every album that lacks loudness tags.
const allAlbums = "alle"

// pickedAlbums in a form asks for the albums picked in the library (L-07).
const pickedAlbums = "auswahl"

// restAlbums in a form asks for those a run that ended early has not measured.
const restAlbums = "rest"

// loudLimit is the most the form that names albums may hold.
const loudLimit = 1 << 20

type loudData struct {
	Run library.LoudRun
	Can bool // false while read-only or without ffmpeg

	Ready, Same, Written int
	Unmeasured           int
	Sample               int  // albums to try the writing on, or 0
	Waits                bool // no sample, as the rest of one waits

	Rows       []library.LoudAlbum // of this page
	Back, More string
}

// loudShown is how many albums a page lists.
const loudShown = 50

func (s *server) soundRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+loudPath, s.loudPage)
	mux.HandleFunc("POST "+loudPath, s.askLoudness)
	mux.HandleFunc("POST "+loudPath+"/schreiben", s.writeLoudness)
	mux.HandleFunc("POST "+loudPath+"/anhalten", s.stopLoudness)
	mux.HandleFunc("GET "+loudPath+"/stand", s.loudState)
	mux.HandleFunc("GET "+doublesPath, s.doublesPage)
	mux.HandleFunc("POST "+doublesPath+"/ausblenden", s.hideDoubles)
	mux.HandleFunc("POST "+doublesPath+"/einblenden", s.showDoubles)
}

func (s *server) loudPage(w http.ResponseWriter, r *http.Request) {
	run := s.library.LoudStatus()
	data := loudData{Run: run, Can: s.library.CanLoud(),
		Ready: run.Count(library.LoudReady), Same: run.Count(library.LoudSame), Written: run.Count(library.LoudWritten),
		Unmeasured: run.Count(library.LoudUnmeasured)}

	data.Waits = s.library.LoudSampleWaits()
	if s.library.CanLoudSample() {
		data.Sample = library.SampleSize
	}

	start, _ := strconv.Atoi(r.URL.Query().Get("ab"))
	start = min(max(start, 0), len(run.Albums))
	end := min(start+loudShown, len(run.Albums))
	data.Rows = run.Albums[start:end]
	if start > 0 {
		data.Back = loudPath + "?ab=" + strconv.Itoa(max(start-loudShown, 0))
	}
	if end < len(run.Albums) {
		data.More = loudPath + "?ab=" + strconv.Itoa(end)
	}
	s.render(w, r, "lautheit", "loud.title", data)
}

// askLoudness queues measuring the albums named, or all that lack values.
func (s *server) askLoudness(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, loudLimit) {
		return
	}
	if r.PostForm.Has(allAlbums) {
		s.toLoud(w, r, s.library.AskAllLoudness())
		return
	}
	if r.PostForm.Has(restAlbums) {
		s.toLoud(w, r, s.library.AskLoudRest())
		return
	}
	folders := r.PostForm[folderField]
	if r.PostForm.Has(pickedAlbums) {
		picked, err := s.library.Picked()
		if err != nil {
			s.fail(w, err)
			return
		}
		folders = picked
	}
	s.toLoud(w, r, s.library.AskLoudness(folders))
}

func (s *server) writeLoudness(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	if !r.PostForm.Has(sampleField) {
		s.toLoud(w, r, s.library.AskLoudWrite())
		return
	}

	// A sample is looked at on the page of the run, as is what it left.
	err := s.library.AskLoudSample()
	if errors.Is(err, library.ErrNoEdit) || errors.Is(err, library.ErrNoLoud) || errors.Is(err, library.ErrLoudBusy) {
		err = nil // sent by a first click, or outdated
	}
	s.toMany(w, r, err)
}

func (s *server) stopLoudness(w http.ResponseWriter, r *http.Request) {
	s.library.StopLoudness()
	s.toLoud(w, r, nil)
}

// toLoud leads to the run; one that is going on shows there, and so does that
// nothing is left to write.
func (s *server) toLoud(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil && !errors.Is(err, library.ErrLoudBusy) && !errors.Is(err, library.ErrNoLoud) {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, loudPath, http.StatusSeeOther)
}

// loudState is how far the run is, for the progress bar.
func (s *server) loudState(w http.ResponseWriter, _ *http.Request) {
	run := s.library.LoudStatus()
	out := scanState{Running: run.Measuring || run.Writing, Read: run.Done, Total: run.Total}
	if run.Err != nil {
		out.Err = run.Err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}
