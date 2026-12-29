package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
)

// The pages that change many albums at once (T-01): the fields, then the one
// preview, the run with its progress and how to take it back.
const (
	manyFormPath = "/auswahl/tags"
	manyPath     = "/durchgang"
	manyWrite    = "/durchgang/schreiben"
	manyRest     = "/durchgang/rest"
	sampleField  = "probe" // only the first albums of the preview
	manyStop     = "/durchgang/stopp"
	manyBack     = "/durchgang/zurueck"
	manyState    = "/durchgang/stand"
	wasField     = "war." // what the form showed in a field
	wallPath     = "/bibliothek"
)

// manyRows is how many albums, and how many changes alike, a page lists.
const manyRows = 50

type manyFormData struct {
	albumcare.ManyForm
	Count   int
	Reading bool // the albums are still read
	Can     bool
	Same    bool // the form sent changed nothing
}

func (s *server) manyFormPage(w http.ResponseWriter, r *http.Request) {
	picked, err := s.library.Picked()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(picked) == 0 {
		http.Redirect(w, r, wallPath+"?"+pickParam+"=1", http.StatusSeeOther)
		return
	}

	data := manyFormData{Count: len(picked), Can: s.albumCare.CanBack(), Same: r.URL.Query().Has(sameKey)}
	data.ManyForm, err = s.albumCare.ManyForm()
	data.Reading = errors.Is(err, library.ErrCounting)
	if err != nil && !data.Reading {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "auswahltags", "edit.title", data)
}

func (s *server) askMany(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, editLimit) {
		return
	}
	var shownAs []library.Field
	for field := range r.PostForm {
		name, ok := strings.CutPrefix(field, wasField)
		if !ok {
			continue
		}
		shownAs = append(shownAs, library.Field{Name: name, Value: r.PostForm.Get(field), Mixed: r.PostForm.Has(mixedField + name)})
	}

	err := s.albumCare.AskMany(wantedFrom(r.PostForm), shownAs)
	if errors.Is(err, library.ErrSame) {
		http.Redirect(w, r, manyFormPath+"?"+sameKey, http.StatusSeeOther)
		return
	}
	s.toMany(w, r, err)
}

func (s *server) toMany(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, manyPath, http.StatusSeeOther)
}

type manyData struct {
	albumcare.Many
	Page        []albumcare.Planned
	Top         []albumcare.Alike
	MoreAlike   int
	Parts       int
	Before      string // the page of albums before this one, or ""
	After       string
	Seen        int
	Can         bool
	Ask         *question
	StandsCount int // changes of the run that can be taken back
	Moving      []movedAlbum
	Twins       []pairRow          // of a search for albums that are there twice
	Only        string             // the album Twins and Barred are narrowed to, or ""
	Here        string             // the address of the page, for its way to reload
	Barred      []albumcare.Unsure // a page of those without a proposal
	BarredParts int
	Earlier     string // the page of them before this one, or ""
	Later       string
	BarredOpen  bool             // the list was open: its pages are turned
	Left        []albumcare.Skip // of the albums left out of a preview
	MoreLeft    int
	Unfinished  albumcare.Unfinished
	HalfBack    int64 // the run whose taking back was broken off, or 0
	Rest        int   // of its changes, those that stand
	SampleSize  int
}

func (s *server) manyPage(w http.ResponseWriter, r *http.Request) {
	data, err := s.manyOf(r.URL.Query())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "durchgang", "many.title", data)
}

func (s *server) manyOf(params url.Values) (manyData, error) {
	now := s.albumCare.Many()
	data := manyData{Many: now, Can: s.albumCare.CanBack(), Seen: now.Done + len(now.Skipped), SampleSize: albumcare.SampleSize}
	data.Top = now.Alike[:min(len(now.Alike), manyRows)]
	data.MoreAlike = len(now.Alike) - len(data.Top)
	data.Parts = pagesOf(max(len(now.Albums), len(now.Moves), len(now.Pairs)), manyRows)
	page, back, more := turn(params, pageField, data.Parts)
	data.Before, data.After = back, more
	data.Page = partOf(now.Albums, page)
	data.Moving = movedAlbums(partOf(now.Moves, page))
	data.Twins = pairRows(now.Pairs, page)
	barred, part := cutList(now.Unsure, manyRows, pageAddress(params, unsureField, ""))
	data.Barred, data.BarredParts, data.Earlier, data.Later = barred, part.Parts, part.Back, part.More
	data.BarredOpen = params.Has(unsureField)
	data.Here = manyPath
	if album := params.Get(albumKey); album != "" {
		data.Here += "?" + url.Values{albumKey: {album}}.Encode()
		if now.Purpose == albumcare.ForTwice {
			focusTwice(&data, album)
		}
	}
	data.Left = now.Skipped[:min(len(now.Skipped), manyRows)]
	data.MoreLeft = len(now.Skipped) - len(data.Left)
	var err error
	if data.Unfinished, err = s.albumCare.Unfinished(); err != nil {
		return data, err
	}

	// A stopped move goes first: two rests of moves would not be told apart.
	if now.Remaining.Purpose == albumcare.ForMove && data.Unfinished.Waiting > 0 {
		data.Remaining = albumcare.Remainder{}
	}

	if err := s.halfBack(&data); err != nil {
		return data, err
	}

	if now.Stage != albumcare.StageDone {
		return data, nil
	}
	stand, err := s.albumCare.Standing(now.Run)
	data.StandsCount = len(stand)
	return data, err
}

// halfBack offers the rest of a run whose taking back was broken off.
func (s *server) halfBack(data *manyData) error {
	run, stand, err := s.albumCare.HalfBack()
	if len(stand) > 0 {
		data.HalfBack, data.Rest = run, len(stand)
	}
	return err
}

// partOf is the part of a list a page shows, from page 0 on.
func partOf[T any](all []T, page int) []T {
	return all[min(page*manyRows, len(all)):min((page+1)*manyRows, len(all))]
}

func (s *server) writeMany(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	write := s.albumCare.AskRun
	if r.PostForm.Has(sampleField) {
		write = s.albumCare.AskSample
	}
	err := write(id)
	if errors.Is(err, library.ErrNoEdit) {
		err = nil // written by a first click, or outdated: the page shows where it stands
	}
	s.toMany(w, r, err)
}

// writeRest writes what a sample left.
func (s *server) writeRest(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	err := s.albumCare.AskRest(id)
	if errors.Is(err, library.ErrNoEdit) || errors.Is(err, albumcare.ErrLoudBusy) {
		err = nil // as above
	}
	s.toMany(w, r, err)
}

func (s *server) stopMany(w http.ResponseWriter, r *http.Request) {
	s.albumCare.StopRun()
	http.Redirect(w, r, manyPath, http.StatusSeeOther)
}

// takeMany takes back what stands of a run of the music.
func (s *server) takeMany(w http.ResponseWriter, r *http.Request) {
	s.takeRun(w, r, runBack{
		queue: s.albumCare.AskBack,
		ask:   s.askMusicBack,
		leave: func(err error) { s.toMany(w, r, err) },
		show:  func(ask question) { s.render(w, r, "durchgang", "many.title", manyData{Ask: &ask}) },
	})
}

// askMusicBack is the question about what stands of a run, an album each.
func (s *server) askMusicBack(run int64) (question, error) {
	stand, err := s.albumCare.Standing(run)
	if err == nil && len(stand) == 0 {
		err = s.albumCare.NoBack()
	}
	if err != nil {
		return question{}, err
	}

	ask := question{Title: say{Key: "care.back.title"}, Text: joined{say{Key: "many.back.count", Args: []any{len(stand)}}},
		Warn: []said{say{Key: "many.back.warn"}}, Action: manyBack, Leave: historyPath,
		Fields: []formValue{{runField, strconv.FormatInt(run, 10)}}, Yes: "care.back.yes", Safe: "history.safe"}
	for _, c := range stand {
		one := named{Name: c.Title, Link: changePath(c.ID), From: libraryPlace(c.Folder)}
		if c.Kind == model.ChangeMove && c.Replaces != c.Folder {
			one.To = libraryPlace(c.Replaces)
		}
		ask.Names = append(ask.Names, one)
	}

	// All changes, not one per album: each disc may have a newer one.
	all, err := s.albumCare.Stands(run)
	if err != nil {
		return ask, err
	}
	newer, err := s.albumCare.Newer(all)
	if err == nil {
		ask.Newer, err = s.rowOf(newer)
	}
	return ask, err
}

func (s *server) manyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+manyFormPath, s.manyFormPage)
	mux.HandleFunc("POST "+manyFormPath, s.askMany)
	mux.HandleFunc("GET "+manyPath, s.manyPage)
	mux.HandleFunc("POST "+manyWrite, s.writeMany)
	mux.HandleFunc("POST "+manyRest, s.writeRest)
	mux.HandleFunc("POST "+manyStop, s.stopMany)
	mux.HandleFunc("POST "+manyBack, s.takeMany)
	mux.HandleFunc("GET "+manyState, s.manyProgress)

	// Removing albums that are there twice (twice.go) goes through the same run.
	mux.HandleFunc("POST "+twiceAskPath, s.askTwice)
	mux.HandleFunc("POST "+twiceRunPath, s.removeTwice)

	// Moving albums (move.go) goes through the same run.
	s.moveRoutes(mux)

	// Merging spellings (spellings.go) writes through the same run.
	mux.HandleFunc("GET "+spellingsPath, s.spellingsPage)
	mux.HandleFunc("POST "+spellingsPath, s.merge)
}

// manyProgress is what the page of a run asks while it goes on.
func (s *server) manyProgress(w http.ResponseWriter, r *http.Request) {
	now := s.albumCare.Many()
	state := scanState{Running: now.Stage == albumcare.StagePlanning || now.Stage == albumcare.StageRunning, Err: noteSaid(now.Err).in(i18n.Pick(r.Header.Get("Accept-Language")))}
	if now.Stage == albumcare.StageRunning {
		state.Read, state.Total = now.Done+len(now.Skipped), now.Total
	}
	answerState(w, state)
}

// musicBack is the run of the music that can be taken back.
func (s *server) musicBack(run int64) (backData, error) {
	stand, err := s.albumCare.Stands(run)
	return backData{Library: model.MusicLibrary, Run: run, Changes: stand}, err
}
