package lyrics

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// ErrSkipped means some chosen texts were not written, as their tracks
// changed or have lyrics now.
var ErrSkipped = model.Unavailable("not all texts were written: their files changed since")

// ErrUnclear means a .txt stays: its encoding or its length is not for sure.
var ErrUnclear = model.Unavailable("some files stay: their encoding is not clear")

// Row is one track on the page of an album's lyrics.
type Row struct {
	Track  model.TrackRow
	Marked bool   // the owner says nothing is sung
	Silent bool   // marked, or its lyrics say so
	Side   string // its file of lyrics, "" for none
	Found  *Found // what a search found, nil if none was made
}

// Found is what the last search has for a track.
type Found struct {
	Lyric  model.Lyric
	Sure   bool
	Failed string // sources that did not answer
	Stamp  string // of the text, sent back with the yes
	Ext    string // what the file would be: ".lrc" or ".elrc"
}

// Page is the lyrics of one album.
type Page struct {
	Album   model.Album
	Rows    []Row
	Waiting bool  // a search or a write waits or runs
	Failed  error // the last one
	Can     bool  // files may be written
	Written int64 // the last change of lyrics, to take it back; 0: none
}

// Album is the page of an album, from the database alone.
func (s *Service) Album(folder string) (Page, error) {
	// The queue first: a job that ends in between has stored by then what is
	// read below.
	queue := s.parts.Queue
	waiting := queue.Busy(runSearch, folder) || queue.Busy(runWrite, folder)
	failed := errors.Join(queue.Err(runSearch, folder), queue.Err(runWrite, folder))

	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return Page{}, err
	}
	marks, err := s.parts.Store.Marks(folder)
	if err != nil {
		return Page{}, err
	}
	finds, err := s.parts.Store.Finds(folder)
	if err != nil {
		return Page{}, err
	}

	out := Page{Album: entry.Album, Can: s.parts.Mode == Writable, Waiting: waiting, Failed: failed}
	for _, track := range entry.Tracks {
		side, _ := checks.Sidecar(track.Name, entry.Lyrics)
		row := Row{Track: track, Marked: marks[track.Name], Side: side.Name}
		row.Silent = row.Marked || track.Lyrics == model.LyricsInstrumental
		// A find for a track that has its file now, or other tags, is of the past.
		if find, ok := finds[track.Name]; ok && offered(queryOf(entry.Album, track), track, find, row.Marked, entry.Lyrics) {
			row.Found = shownFind(find)
		}
		out.Rows = append(out.Rows, row)
	}

	out.Written, err = s.parts.Changes.LastText(folder)
	return out, err
}

func shownFind(find repos.Find) *Found {
	return &Found{Lyric: find.Lyric, Sure: find.Sure, Failed: find.Failed, Stamp: model.ContentSum(find.Lyric.Text), Ext: match.LyricExt(find.Lyric.Text)}
}

// AskSearch queues the search for one track, or, for "", for all of an album
// that have no lyrics. A track with a file of lyrics or marked as
// instrumental is never searched.
func (s *Service) AskSearch(folder, name string) error {
	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return err
	}
	if _, ok := trackOf(entry, name); name != "" && !ok {
		return ErrNoTrack
	}
	return jobs.AddData(s.parts.Queue, runSearch, folder, wantedText{Name: []byte(name)}, s.searchWork)
}

// search returns how many texts it found and the sources that did not answer,
// too.
func (s *Service) search(ctx context.Context, folder, name string) (texts int, down []model.LyricSource, err error) {
	entry, err := s.parts.Albums.Entry(folder)
	if err != nil {
		return texts, down, err
	}
	marks, err := s.parts.Store.Marks(folder)
	if err != nil {
		return texts, down, err
	}

	songs := s.parts.Songs()
	for _, track := range entry.Tracks {
		if !wanted(entry, track, marks, name) {
			continue
		}
		q := queryOf(entry.Album, track)
		if q.Artist == "" || q.Title == "" {
			continue
		}
		find, err := best(ctx, songs, q)
		if err != nil {
			return texts, down, err
		}
		down = songs.Down()
		find.Name, find.Asked, find.Failed = track.Name, q, sources(down)
		if err := s.parts.Store.PutFind(folder, find); err != nil {
			return texts, down, err
		}
		if find.Lyric.Text != "" {
			texts++
		}
	}
	return texts, down, nil
}

// wanted says whether a search is to ask about a track; name picks one, ""
// all without lyrics.
func wanted(entry model.Entry, track model.TrackRow, marks map[string]bool, name string) bool {
	_, side := checks.Sidecar(track.Name, entry.Lyrics)
	if track.Problem != "" || marks[track.Name] || side || track.Lyrics == model.LyricsInstrumental {
		return false
	}
	// Words in the tag alone: only when the owner asks for this track.
	if name == "" {
		return track.Lyrics == model.LyricsNone
	}
	return track.Name == name
}

// best takes the best text of all sources; a sure one ends the round, as
// nothing beats it.
func best(ctx context.Context, songs Songs, q model.LyricQuery) (repos.Find, error) {
	var out repos.Find
	err := songs.Each(ctx, q, func(found model.Lyric) bool {
		if out.Lyric.Text == "" || match.BetterLyric(q, found, out.Lyric) {
			out.Lyric, out.Sure = found, match.SureLyric(q, found)
		}
		return out.Sure
	})
	return out, err
}

func sources(down []model.LyricSource) string {
	names := make([]string, len(down))
	for i, source := range down {
		names[i] = string(source)
	}
	return strings.Join(names, ", ")
}

// AskWrite queues writing the chosen texts: each track's name with the stamp
// of the text the page showed.
func (s *Service) AskWrite(folder string, chosen map[string]string) error {
	if err := s.writable(); err != nil {
		return err
	}
	if _, err := s.parts.Albums.Entry(folder); err != nil {
		return err
	}
	if len(chosen) == 0 {
		return nil
	}
	var texts []chosenText
	for _, name := range slices.Sorted(maps.Keys(chosen)) {
		texts = append(texts, chosenText{Name: []byte(name), Stamp: chosen[name]})
	}
	return jobs.AddData(s.parts.Queue, runWrite, folder, written{Chosen: texts}, s.writeWork)
}
