// Package lyrics looks for the texts of songs, changes them and writes them
// beside the tracks (Y-01 to Y-06).
//
//	button ─► jobs: ask the sources ─► kept in the database ─► page
//	page, ticked ─► jobs: look at the files ─► plan ─► change (undo in the history)
//
// A page reads only the database. Nothing is written into a tag.
package lyrics

import (
	"context"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

const (
	runSearch jobs.Kind = "lyrics.search"
	runWrite  jobs.Kind = "lyrics.write"
)

var (
	// ErrReadOnly means nothing is written now: the read-only switch is on.
	ErrReadOnly = model.ErrReadOnly
	// ErrStale means the files are no longer what the page showed.
	ErrStale = model.Unavailable("the lyrics changed since; look again")
	// ErrNoTrack means the album has no track of this name.
	ErrNoTrack = model.NotFound("no such track")
)

// Songs finds the texts of songs, see the driver of the sources.
type Songs interface {
	Each(ctx context.Context, q model.LyricQuery, see func(model.Lyric) (enough bool)) error
	Down() []model.LyricSource
}

// Mode says whether files may be written.
type Mode int

const (
	ReadOnly Mode = iota
	Writable
)

// Parts is what the service works with.
type Parts struct {
	Albums  *repos.Albums
	Store   *repos.Lyrics
	Changes *change.Service
	Folders files.Folders
	Queue   *jobs.Queue
	Sweeps  *jobs.Queue  // searches over many albums; a single one does not wait
	Songs   func() Songs // starts a run through the sources
	Mode    Mode
}

// Service is the lyrics of the music library.
type Service struct {
	parts Parts
	swept atomic.Pointer[sums] // of the last search of many
}

// New returns the service.
func New(parts Parts) *Service { return &Service{parts: parts} }

// add queues a job of one album.
func (s *Service) add(kind jobs.Kind, key string, run func(context.Context) error) error {
	return s.parts.Queue.Add(jobs.Job{Kind: kind, Key: key, Run: run})
}

// writable refuses while the read-only switch is on.
func (s *Service) writable() error {
	if s.parts.Mode != Writable {
		return ErrReadOnly
	}
	return nil
}

// trackOf finds a track of an album by its file.
func trackOf(entry model.Entry, name string) (model.TrackRow, bool) {
	i := slices.IndexFunc(entry.Tracks, func(t model.TrackRow) bool { return t.Name == name })
	if i < 0 {
		return model.TrackRow{}, false
	}
	return entry.Tracks[i], true
}

// now reads an album from its files, as a write needs it.
func (s *Service) now(folder string) (model.Entry, error) {
	found, err := scan.Here(s.parts.Folders, model.Place{Root: model.RootLibrary, Rel: folder})
	if err != nil {
		return model.Entry{}, err
	}
	return checks.Entry(found), nil
}

func (s *Service) sum(file string) (string, error) {
	return scan.SumAt(s.parts.Folders, model.Place{Root: model.RootLibrary, Rel: file})
}

// write plans, previews and applies the texts of one album; run is the number
// of a run of many, or 0. still looks under the lock whether the plan holds,
// nil: the hashes of the plan say enough.
func (s *Service) write(entry model.Entry, write []plan.TextFile, away []plan.Gone, run int64, still func() error) error {
	title := entry.Album.Title
	if entry.Album.Artist != "" {
		title += " – " + entry.Album.Artist
	}
	planned, err := plan.Texts(title, entry.Album.Folder, write, away, time.Now())
	if err != nil {
		return err
	}
	planned.Run = run
	stored, err := s.parts.Changes.Preview(planned, model.OriginOwner)
	if err != nil {
		return err
	}
	return s.parts.Changes.ApplyIf(stored.ID, still)
}

// beside is the name of a file of lyrics for a track: "A/01 Fog.lrc".
func beside(folder, track, ext string) string {
	return path.Join(folder, strings.TrimSuffix(track, path.Ext(track))+ext)
}
