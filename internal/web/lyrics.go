package web

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/services/lyrics"
)

// The pages of lyrics (Y-01 to Y-06): of an album, the editor of a track and
// the plain lyrics of all albums.
const (
	lyricsPath = "/liedtexte"
	textPath   = "/liedtext"
	plainPath  = "/wartung/liedtexte"
	noneKey    = "nichts" // the yes came without a tick

	fileField  = "datei" // a track's file name
	draftField = "entwurf"
	yesField   = "ja" // what is ticked
	stampsUnd  = "s." // the stamp of what was ticked, by its name
	markField  = "instrumental"
	markOn     = "1"
	textLimit  = 2 << 20
	plainLimit = 64 << 10
)

func (s *server) lyricsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+lyricsPath+"/{folder...}", s.lyricsPage)
	mux.HandleFunc("POST "+lyricsPath+"-suchen/{folder...}", s.searchLyrics)
	mux.HandleFunc("POST "+lyricsPath+"-schreiben/{folder...}", s.writeLyrics)
	mux.HandleFunc("POST "+lyricsPath+"-instrumental/{folder...}", s.markLyrics)
	mux.HandleFunc("GET "+textPath+"/{folder...}", s.textPage)
	mux.HandleFunc("POST "+textPath+"/{folder...}", s.checkText)
	mux.HandleFunc("POST "+textPath+"-speichern/{folder...}", s.saveText)
	mux.HandleFunc("GET "+plainPath, s.plainPage)
	mux.HandleFunc("POST "+plainPath, s.convertPlain)
	mux.HandleFunc("GET "+manyWordsPath, s.manyWordsPage)
	mux.HandleFunc("POST "+manyWordsPath, s.searchMany)
	mux.HandleFunc("POST "+manyWordsStop, s.stopSearchMany)
	mux.HandleFunc("POST "+manyWordsSure, s.writeSure)
}

func lyricsURL(folder string) string { return lyricsPath + "/" + escapePath(folder) }

func textURL(folder, name string) string {
	return textPath + "/" + escapePath(folder) + "?" + fileField + "=" + url.QueryEscape(name)
}

// lyricsData is the page of an album's lyrics.
type lyricsData struct {
	lyrics.Page
	Found    []lyrics.Row // with a text to say yes to
	Search   bool         // some track can be searched
	Heads    []disc       // per row the disc that begins with it
	Unticked bool         // the yes came without a tick
	Care     *careNext
	Self     string // the address of the page that keeps saying what follows
}

func (s *server) lyricsPage(w http.ResponseWriter, r *http.Request) {
	page, err := s.Lyrics.Album(folderOf(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	from := findingOf(r.URL.Query(), model.HintNoLyrics)
	data := lyricsData{Page: page, Self: withFinding(lyricsURL(page.Album.Folder), from), Unticked: r.URL.Query().Has(noneKey)}
	tracks := make([]model.TrackRow, len(page.Rows))
	for i, row := range page.Rows {
		tracks[i] = row.Track
		if row.Found != nil && row.Found.Lyric.Text != "" {
			data.Found = append(data.Found, row)
		}
		data.Search = data.Search || searchable(row)
	}
	data.Heads = discHeads(tracks)
	if !page.Waiting {
		if data.Care, err = s.nextCare(page.Album.Folder, from, model.HintNoLyrics); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "liedtexte", "lyrics.title", data)
}

// searchable says whether the album's search would ask about a track.
func searchable(row lyrics.Row) bool {
	return !row.Silent && row.Side == "" && row.Track.Lyrics == model.LyricsNone && row.Track.Problem == ""
}

func (s *server) searchLyrics(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	s.toLyrics(w, r, folder, s.Lyrics.AskSearch(folder, r.PostForm.Get(fileField)))
}

func (s *server) writeLyrics(w http.ResponseWriter, r *http.Request) {
	// Each long Japanese file name is in the form twice, nine bytes a letter.
	if !readForm(w, r, manyLimit) {
		return
	}
	folder := folderOf(r)
	chosen := ticked(r.PostForm)
	if len(chosen) == 0 {
		http.Redirect(w, r, lyricsURL(folder)+"?"+noneKey+"=", http.StatusSeeOther)
		return
	}
	from := s.heldIn(folder, "", model.HintNoLyrics) // before the write takes it out
	s.goOn(w, r, withFinding(lyricsURL(folder), from), s.Lyrics.AskWrite(folder, chosen))
}

// ticked is what a form says yes to, each with the stamp of what it showed.
func ticked(form url.Values) map[string]string {
	out := map[string]string{}
	for _, name := range form[yesField] {
		out[name] = form.Get(stampsUnd + name)
	}
	return out
}

func (s *server) markLyrics(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, formLimit) {
		return
	}
	folder := folderOf(r)
	singing := model.Sung
	if r.PostForm.Get(markField) == markOn {
		singing = model.Instrumental
	}
	from := s.heldIn(folder, "", model.HintNoLyrics)
	s.goOn(w, r, withFinding(lyricsURL(folder), from), s.Lyrics.Mark(folder, r.PostForm.Get(fileField), singing))
}

func (s *server) toLyrics(w http.ResponseWriter, r *http.Request, folder string, err error) {
	s.goOn(w, r, lyricsURL(folder), err)
}

// textData is the editor of one track, with the preview once one was asked for.
type textData struct {
	lyrics.Draft
	Input   lyrics.Input
	Checked *lyrics.Checked
	Sent    string // names the draft in the tab the preview was made of (liedtext.js)
	Queue   sounds // the tracks of the album
	At      int    // the track edited in Queue; -1: it cannot be played
}

// Words are a text as the track is heard by it.
func (d textData) Words(text string) sungLines { return sungLines{Lines: lines(text), At: d.At} }

// Source is the address of the track's sound in the queue, else "".
func (d textData) Source() string {
	if d.At < 0 {
		return ""
	}
	var list playing
	if err := json.Unmarshal([]byte(d.Queue.JSON), &list); err != nil {
		return ""
	}
	return list.Tracks[d.At].Source
}

// showText is the editor with what plays the track.
func (s *server) showText(w http.ResponseWriter, r *http.Request, data textData) {
	entry, err := s.Library.Album(data.Album.Folder)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data.Queue, data.At = soundsOf(entry), -1
	for i, track := range entry.Tracks {
		if track.Name == data.Track.Name {
			data.At = data.Queue.At[i]
		}
	}
	s.render(w, r, "liedtext", "lyrics.edit", data)
}

func (s *server) textPage(w http.ResponseWriter, r *http.Request) {
	draft, err := s.Lyrics.Draft(folderOf(r), r.URL.Query().Get(fileField))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.showText(w, r, textData{Draft: draft, Input: lyrics.Input{Stamp: draft.Stamp, Text: draft.Text}})
}

func (s *server) checkText(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, textLimit) {
		return
	}
	in := lyrics.Input{Stamp: r.PostForm.Get(stampField), Text: r.PostForm.Get("text"),
		Shift: r.PostForm.Get("um"), From: r.PostForm.Get("von"), To: r.PostForm.Get("bis")}
	checked, err := s.Lyrics.Check(folderOf(r), r.PostForm.Get(fileField), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The field keeps what was shifted: a second preview must not shift again.
	if !checked.Wrong {
		in.Text, in.Shift, in.From, in.To = checked.Result, "", "", ""
	}
	s.showText(w, r, textData{Draft: checked.Draft, Input: in, Checked: &checked, Sent: r.PostForm.Get(draftField)})
}

func (s *server) saveText(w http.ResponseWriter, r *http.Request) {
	if !readForm(w, r, textLimit) {
		return
	}
	folder := folderOf(r)
	from := s.heldIn(folder, "", model.HintNoLyrics)
	err := s.Lyrics.AskSave(folder, r.PostForm.Get(fileField), r.PostForm.Get(stampField), r.PostForm.Get("text"))
	s.goOn(w, r, withFinding(lyricsURL(folder), from), err)
}

// plainData is a page of the plain lyrics with the ways to those beside it.
type plainData struct {
	lyrics.Plains
	Before, After string
	Query         template.URL // which plain lyrics are listed, sent with the yes
	Pickable      bool         // some album has something to tick
	Unticked      bool         // the yes came without a tick
	Care          *careNext    // on the page of one album
}

func (s *server) plainPage(w http.ResponseWriter, r *http.Request) {
	plains, err := s.plains(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	query := r.URL.Query()
	data := plainData{Plains: plains, Unticked: query.Has(noneKey)}
	query.Del(noneKey)
	data.Query = template.URL(query.Encode())
	data.Pickable = slices.ContainsFunc(plains.Albums, func(a lyrics.PlainAlbum) bool { return len(a.Convert)+len(a.Spare) > 0 })
	_, data.Before, data.After = turn(query, pageField, pagesOf(plains.Total, lyrics.PlainsShown))
	if album := query.Get("album"); album != "" {
		if data.Care, err = s.nextCare(album, left(len(plains.Albums), model.HintPlain), model.HintPlain); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.render(w, r, "klartext", "lyrics.plain.title", data)
}

// lyricsError says in the owner's language why lyrics were not written.
func lyricsError(lang i18n.Lang, err error) string {
	switch {
	case errors.Is(err, jobs.ErrGivenUp):
		return i18n.T(lang, "job.givenup")
	case errors.Is(err, lyrics.ErrStale):
		return i18n.T(lang, "lyrics.stale")
	case errors.Is(err, lyrics.ErrSkipped):
		return i18n.T(lang, "lyrics.skipped")
	case errors.Is(err, lyrics.ErrUnclear):
		return i18n.T(lang, "lyrics.unclear")
	}
	return err.Error()
}
