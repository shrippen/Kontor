package web

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/library"
)

// Listening beside the albums (L-10): folders of the inbox and books. A list
// that needs the disk is not part of its page: a button fetches it.
const (
	inboxTonePath       = "/ton/eingang"
	inboxTracksPath     = inboxTonePath + "/titel"
	bookTonePath        = "/ton/hoerbuch"
	bookChaptersPath    = bookTonePath + "/kapitel"
	arrivalTonePath     = inboxTonePath + "/hoerbuch"
	arrivalChaptersPath = arrivalTonePath + "/kapitel"
	shelfParam          = "bib"
)

// hearing is a list of tracks or chapters, as the template "hearing" shows it.
type hearing struct {
	Queue  string // for data-queue
	Tracks []heardRow
	Cues   []cueRow // of a book; else Tracks are listed
}

type heardRow struct {
	At     int
	Title  string
	Length time.Duration
}

type cueRow struct {
	File    int
	Seconds string // in that file
	Title   string
	Start   time.Duration // in the book
}

func (s *server) hearRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+inboxTonePath, s.toneOf(func(q url.Values, how library.Listening) (library.Tone, error) {
		return s.Inbox.Listen(q.Get(folderParam), q.Get(fileParam), how)
	}))
	mux.HandleFunc("GET "+bookTonePath, s.toneOf(func(q url.Values, how library.Listening) (library.Tone, error) {
		return s.Books.Listen(q.Get(shelfParam), q.Get(folderParam), q.Get(fileParam), how)
	}))
	mux.HandleFunc("GET "+arrivalTonePath, s.toneOf(func(q url.Values, how library.Listening) (library.Tone, error) {
		return s.Books.ListenArrival(q.Get(folderParam), q.Get(fileParam), how)
	}))
	mux.HandleFunc("GET "+inboxTracksPath, s.inboxTracks)
	mux.HandleFunc("GET "+bookChaptersPath, s.bookChapters)
	mux.HandleFunc("GET "+arrivalChaptersPath, s.arrivalChapters)
}

func (s *server) inboxTracks(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderParam)
	tracks, err := s.Inbox.Heard(folder)
	if err != nil {
		s.failTone(w, r, err)
		return
	}
	list := playing{Key: inboxTonePath + "?" + folder, Title: folder, Link: inboxPath, Cover: s.inboxCover(folder)}
	var out hearing
	for _, track := range tracks {
		row := model.TrackRow{Track: track.Track, Name: track.Name, Title: tagOf(track.Track, model.TagTitle), Artist: tagOf(track.Track, model.TagArtist)}
		out.Tracks = append(out.Tracks, heardRow{At: len(list.Tracks), Title: track.Name, Length: track.Length})
		list.Tracks = append(list.Tracks, soundOf(inboxTonePath, url.Values{folderParam: {folder}}, row))
	}
	out.Queue = list.json()
	s.fragment(w, r, out)
}

// inboxCover is the address of the picture of a folder of the inbox, "" for
// none.
func (s *server) inboxCover(folder string) string {
	color, sum, err := s.Inbox.CoverOf(folder)
	if err != nil || color == "" {
		return ""
	}
	return musicCoverAt(folder, sum)
}

// tagOf is the first value of a tag, "" without one.
func tagOf(track model.Track, tag string) string {
	if values := track.Tags[tag]; len(values) > 0 {
		return values[0]
	}
	return ""
}

func (s *server) bookChapters(w http.ResponseWriter, r *http.Request) {
	name, folder := r.URL.Query().Get(shelfParam), r.URL.Query().Get(folderParam)
	sound, err := s.Books.Sound(name, folder)
	if err != nil {
		s.failTone(w, r, err)
		return
	}
	list := playing{Link: bookPath(name, folder), Cover: thumbPath(name, folder)}
	s.fragment(w, r, chaptersOf(sound, list, bookTonePath, url.Values{shelfParam: {name}, folderParam: {folder}}))
}

func (s *server) arrivalChapters(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get(folderParam)
	sound, err := s.Books.ArrivalSound(folder)
	if err != nil {
		s.failTone(w, r, err)
		return
	}
	cover := arrivalPath + "/cover?" + url.Values{folderField: {folder}}.Encode()
	list := playing{Key: arrivalTonePath + "?" + folder, Link: inboxPath, Cover: cover}
	s.fragment(w, r, chaptersOf(sound, list, arrivalTonePath, url.Values{folderParam: {folder}}))
}

// chaptersOf has the files of a book as the queue, each chapter as a place in
// it.
func chaptersOf(sound books.Sound, list playing, path string, query url.Values) hearing {
	list.Title, list.Artist = sound.Title, sound.Author
	for _, file := range sound.Files {
		row := model.TrackRow{Track: file.Track, Name: file.Name}
		if len(sound.Files) == 1 {
			row.Title = sound.Title
		}
		list.Tracks = append(list.Tracks, soundOf(path, query, row))
	}
	out := hearing{}
	for _, cue := range sound.Cues {
		title := strings.TrimSpace(cue.Title)
		if title == "" {
			title = strconv.Itoa(len(out.Cues) + 1)
		}
		out.Cues = append(out.Cues, cueRow{File: cue.File, Seconds: cueAt(cue.At), Title: title, Start: cue.Start})
	}
	nameChapters(list.Tracks, sound.Cues, out.Cues)
	out.Queue = list.json()
	return out
}

// nameChapters gives each file the chapters heard in it, first the one that
// runs on from the file before.
func nameChapters(tracks []queued, cues []books.Cue, rows []cueRow) {
	running := ""
	for file := range tracks {
		var in []chapterAt
		for i, cue := range cues {
			if cue.File == file {
				in = append(in, chapterAt{At: cue.At.Seconds(), Title: rows[i].Title})
			}
		}
		if running != "" && (len(in) == 0 || in[0].At > 0) {
			in = append([]chapterAt{{Title: running}}, in...)
		}
		if len(in) > 0 {
			running = in[len(in)-1].Title
		}
		tracks[file].Chapters = in
	}
}

// cueAt is a place in a track as data-cue holds it.
func cueAt(at time.Duration) string { return strconv.FormatFloat(at.Seconds(), 'f', 3, 64) }

// fragment answers with a part of a page, which player.js puts into it.
func (s *server) fragment(w http.ResponseWriter, r *http.Request, data hearing) {
	var out strings.Builder
	err := s.pages["eingang"].ExecuteTemplate(&out, "hearing", view{Lang: langOf(r), Data: data})
	if err != nil {
		slog.Error("list to listen to", "err", err)
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(out.String()))
}

func inboxListURL(folder string) string {
	return inboxTracksPath + "?" + url.Values{folderParam: {folder}}.Encode()
}

func bookListURL(library, folder string) string {
	return bookChaptersPath + "?" + url.Values{shelfParam: {library}, folderParam: {folder}}.Encode()
}

func arrivalListURL(folder string) string {
	return arrivalChaptersPath + "?" + url.Values{folderParam: {folder}}.Encode()
}
