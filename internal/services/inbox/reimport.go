package inbox

import (
	"time"

	"kontor/internal/files/watch"
	"kontor/internal/model"
)

// An import of auto that failed outside the folder (MusicBrainz busy, say)
// stores nothing: the next pass tries it again, at the latest on the beat of
// Watch. The row says so; a restart forgets it, as its first pass tries anew.

// Reimport is the next try of an import, as the row says it.
type Reimport struct {
	At   time.Time // at the latest
	Soon bool      // At is past
}

// reimport is the failed try: the row it failed on and when the next comes.
type reimport struct {
	since    stamp
	searched time.Time
	at       time.Time
}

func (s *Service) noteReimport(f model.Found) {
	// Without the monotonic clock: at is a time of day.
	at := s.now().Add(watch.Every).Round(0)
	s.reimports.Store(f.Folder, reimport{since: stampOf(f), searched: f.Searched, at: at})
}

// sayReimports gives the rows a pass would import their next try. After a
// copy of the database was put back nothing is imported; asked once for all.
func (s *Service) sayReimports(rows []Result) error {
	resting, err := s.changes.Resting()
	if err != nil || resting {
		return err
	}
	for i := range rows {
		r := &rows[i]
		if r.Auto && !r.Computing && !r.Queued && !r.Importing {
			r.Reimport = s.reimportOf(r.Found)
		}
	}
	return nil
}

// reimportOf is the next try of the row f, nil if none comes: nothing failed
// since it changed, or the inbox cannot be read.
func (s *Service) reimportOf(f model.Found) *Reimport {
	kept, ok := s.reimports.Load(f.Folder)
	if !ok {
		return nil
	}
	p := kept.(reimport)
	if !p.since.holds(f) || !p.searched.Equal(f.Searched) || s.Stalled() != "" {
		return nil
	}

	return &Reimport{At: p.at, Soon: !p.at.After(s.now())}
}
