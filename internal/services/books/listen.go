package books

import (
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Listening to the chapters of a book, on the shelf or in the inbox (L-10).
// Only reading, and no place in the book is kept.
//
//	chapters count over all files:  0:00 ──── 1.mp3 ────┬─── 2.mp3 ───►
//	a cue is a place in one file:        Cue{0, 0:40}   Cue{1, 0:00}

// UsePlayer lets formats that browsers cannot play be converted.
func (s *Service) UsePlayer(p files.Converting) { s.player = p }

// Cue is where a chapter is heard from.
type Cue struct {
	File  int           // of Sound.Files
	At    time.Duration // in that file
	Start time.Duration // in the book
	Title string
}

// Sound is a book to listen to: its audio files and its chapters.
type Sound struct {
	Title, Author string
	Files         []SoundFile
	Cues          []Cue // without chapters, one for each file
}

// SoundFile is an audio file of a book.
type SoundFile struct {
	Name string // below the folder of the book
	model.Track
}

// onDisk is a book as it lies on the disk.
type onDisk struct {
	folders files.Folders
	place   model.Place // of its folder
	book    model.Book
	files   []string // its audio files; reading them tells their order
	broken  map[string]bool
}

// add takes a file of the book; a broken one has its place in the order, but
// is not heard.
func (h *onDisk) add(name string, problem string) {
	h.files = append(h.files, name)
	if problem != "" {
		h.broken[name] = true
	}
}

// lying is a book of a library, only files the catalogue names.
func (s *Service) lying(library, folder string) (onDisk, error) {
	book, err := s.Book(library, folder)
	if err != nil {
		return onDisk{}, err
	}
	out := onDisk{folders: s.shelves[library].Folders, place: model.Place{Root: model.RootLibrary, Rel: book.Folder}, book: book.Book, broken: map[string]bool{}}
	for _, file := range book.Files {
		if scan.Music(file.Name) {
			out.add(file.Name, file.Problem)
		}
	}
	return out, nil
}

// arriving is a waiting book. Its chapters are those it is to be taken in
// with.
func (s *Service) arriving(folder string) (onDisk, []model.Chapter, error) {
	if s.in == nil {
		return onDisk{}, nil, ErrNoBook
	}
	waiting, err := s.in.Waiting.Get(folder)
	if err != nil {
		return onDisk{}, nil, err
	}
	lib := s.shelves[waiting.Library]
	if lib == nil {
		return onDisk{}, nil, ErrNoBook
	}
	out := onDisk{folders: lib.Folders, place: model.Place{Root: model.RootInbox, Rel: waiting.Folder}, book: waiting.Wanted(), broken: map[string]bool{}}
	for _, file := range waiting.Files[:min(waiting.Audio, len(waiting.Files))] {
		out.add(file.Name, file.Problem)
	}
	chapters := waiting.Chapters
	if waiting.Chosen != nil && joins(waiting) {
		chapters = waiting.Chosen.Chapters
	}
	return out, chapters, nil
}

// Sound reads what the chapters of a book of a library need to be heard. It
// reads the disk: a page asks for it apart from itself.
func (s *Service) Sound(library, folder string) (Sound, error) {
	book, err := s.Book(library, folder)
	if err != nil {
		return Sound{}, err
	}
	what, err := s.lying(library, folder)
	if err != nil {
		return Sound{}, err
	}
	return what.sound(book.Chapters)
}

// ArrivalSound is Sound of a waiting book.
func (s *Service) ArrivalSound(folder string) (Sound, error) {
	what, chapters, err := s.arriving(folder)
	if err != nil {
		return Sound{}, err
	}
	return what.sound(chapters)
}

// Listen returns a file of a book of a library to listen to. The caller closes
// Tone.File.
func (s *Service) Listen(library, folder, name string, how files.Listening) (files.Tone, error) {
	what, err := s.lying(library, folder)
	return s.tone(what, err, name, how)
}

// ListenArrival is Listen of a waiting book.
func (s *Service) ListenArrival(folder, name string, how files.Listening) (files.Tone, error) {
	what, _, err := s.arriving(folder)
	return s.tone(what, err, name, how)
}

// tone opens a file of a book, if the book names it.
func (s *Service) tone(what onDisk, err error, name string, how files.Listening) (files.Tone, error) {
	if errors.Is(err, ErrNoBook) || errors.Is(err, ErrNoLibrary) || err == nil && (!slices.Contains(what.files, name) || what.broken[name]) {
		return files.Tone{}, files.ErrNoTrack
	}
	if err != nil {
		return files.Tone{}, err
	}
	place := what.fileAt(name)
	track, err := scan.Heard(what.folders, place)
	if errors.Is(err, files.ErrSlow) {
		return files.Tone{}, err
	}
	if err != nil {
		return files.Tone{}, files.ErrNoTrack
	}
	return files.Listen(what.folders, place, files.Hearable{Codec: track.Audio.Codec, Length: track.Length}, how, s.player)
}

func (h onDisk) fileAt(name string) model.Place {
	return model.Place{Root: h.place.Root, Rel: path.Join(h.place.Rel, name)}
}

// heard reads the files of a book, in the order the catalogue has them in: that
// of the reading (inOrder). Whole is false if one that should be whole cannot
// be read; a file that is not to be heard has its Problem set.
func (h onDisk) heard() (tracks []model.Track, whole bool, err error) {
	whole = true
	for _, name := range h.files {
		track, err := scan.Heard(h.folders, h.fileAt(name))
		if errors.Is(err, files.ErrSlow) {
			return nil, false, err
		}
		track.Place = h.fileAt(name)
		if err != nil || h.broken[name] {
			track.Problem = "unheard"
			whole = whole && h.broken[name]
		}
		tracks = append(tracks, track)
	}
	InOrder(tracks)
	return tracks, whole, nil
}

// span is how long a file counts towards the starts of the chapters: as the
// reading summed it up, without the silence of its encoder (withoutSilence).
func (h onDisk) span(track model.Track) (time.Duration, error) {
	silence, err := files.Timely(func() (time.Duration, error) { return scan.Silence(h.folders, track) }, nil)
	if errors.Is(err, files.ErrSlow) {
		return 0, err
	}
	if err != nil {
		return track.Length, nil // the reading keeps it, too
	}
	return max(track.Length-silence, 0), nil
}

// sound reads the files and finds each chapter in one of them. If one cannot
// be read the chapters no longer fit: then each file is a cue. Without any
// file there is nothing to hear.
func (h onDisk) sound(chapters []model.Chapter) (Sound, error) {
	out := Sound{Title: h.book.Title, Author: strings.Join(h.book.Authors, ", ")}
	tracks, whole, err := h.heard()
	if err != nil {
		return out, err
	}
	if !whole {
		chapters = nil
	}

	var starts []time.Duration
	var end time.Duration
	for _, track := range tracks {
		if track.Problem != "" {
			continue
		}
		span, err := h.span(track)
		if err != nil {
			return out, err
		}
		name := strings.TrimPrefix(track.Place.Rel, h.place.Rel+"/")
		out.Files = append(out.Files, SoundFile{Name: name, Track: track})
		starts = append(starts, end)
		end += span
	}
	if len(out.Files) == 0 {
		return out, files.ErrNoTrack
	}

	for i, chapter := range chapters {
		// The chapter of a broken file has no length: the next would play.
		empty := i+1 < len(chapters) && chapters[i+1].Start == chapter.Start
		if chapter.Start >= end || empty {
			continue
		}
		// The last file that starts by then; one without a length starts with the next.
		file, _ := slices.BinarySearch(starts, chapter.Start+1)
		file--
		out.Cues = append(out.Cues, Cue{File: file, At: chapter.Start - starts[file], Start: chapter.Start, Title: chapter.Title})
	}
	if len(out.Cues) > 0 {
		return out, nil
	}
	for i, file := range out.Files {
		out.Cues = append(out.Cues, Cue{File: i, Start: starts[i], Title: strings.TrimSuffix(path.Base(file.Name), path.Ext(file.Name))})
	}
	return out, nil
}
