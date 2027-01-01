package fetch

import (
	"context"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
)

var (
	// ErrEmpty means the form names no album.
	ErrEmpty = model.BadInput("name an artist and a title, or an address")
	// ErrAddress means the address is not of the web.
	ErrAddress = model.BadInput("need an address of http or https")
	// ErrNoHit means the hit is of an older search.
	ErrNoHit = model.Unavailable("this hit is gone; search again")
)

// search is the last one the owner asked for; in memory only.
type search struct {
	id            int
	artist, title string
	running       bool
	hits          []Hit
	refs          []plugin.Release // as the plugins named them, by hit
	failed        []model.Flaw
	aim           aim
}

// aim says what a search is for.
type aim int

const (
	anyCopy    aim = iota
	betterCopy     // lossless, of an album the library has (Z-12)
)

// Hit is one release a search found.
type Hit struct {
	Plugin  string
	Title   string
	Artist  string
	Date    string
	Tracks  int
	Quality model.Quality
}

// Search asks every plugin for an album, beside the caller (P-06).
func (s *Service) Search(artist, title string) error { return s.seek(artist, title, anyCopy) }

// Better is Search for a lossless copy of an album the library has: lossy hits
// are left out, and the one taken is fetched although the album is there.
func (s *Service) Better(artist, title string) error { return s.seek(artist, title, betterCopy) }

func (s *Service) seek(artist, title string, sought aim) error {
	artist, title = strings.TrimSpace(short(artist)), strings.TrimSpace(short(title))
	if artist == "" && title == "" {
		return ErrEmpty
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.ordered()
	if err != nil {
		return err
	}
	s.found = search{id: s.found.id + 1, artist: artist, title: title, running: true, aim: sought}
	id := s.found.id
	var asked []*source
	for _, row := range rows {
		if src := s.sources[row.Name]; row.Enabled && src.can(plugin.CanSearch) && src.can(plugin.CanFetch) {
			asked = append(asked, src)
		}
	}
	s.asking++
	s.beside.Start(func(ctx context.Context) {
		defer func() {
			s.mu.Lock()
			s.asking--
			s.mu.Unlock()
		}()
		for _, src := range asked {
			s.ask(ctx, id, src, plugin.Query{Artist: artist, Title: title})
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.found.id == id {
			s.found.running = false
		}
	})
	return nil
}

// ask adds the hits of one plugin to the search id, unless a newer one runs.
func (s *Service) ask(ctx context.Context, id int, src *source, query plugin.Query) {
	name := src.plugin.Name
	var releases []plugin.Release
	access, err := s.access(src)
	flaw := model.Flaw{Kind: model.FlawKey, Plugin: name}
	if err == nil {
		if releases, err = src.plugin.Search(ctx, access, query); err != nil {
			flaw = pluginFlaw(err, name, "")
			flaw.Plugin = name
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.found.id != id {
		return
	}
	if err != nil {
		s.found.failed = append(s.found.failed, flaw)
		return
	}
	for _, r := range releases {
		if r.Ref == "" || s.found.aim == betterCopy && qualityOf(r.Quality) == model.QualityLossy {
			continue
		}
		s.found.refs = append(s.found.refs, r)
		s.found.hits = append(s.found.hits, Hit{Plugin: name, Title: short(r.Title), Artist: short(r.Artist),
			Date: short(r.Date), Tracks: max(r.Tracks, 0), Quality: qualityOf(r.Quality)})
	}
}

// Take queues the hit at index of the search id.
func (s *Service) Take(id, index int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.found.id || index < 0 || index >= len(s.found.hits) {
		return ErrNoHit
	}
	hit, release := s.found.hits[index], s.found.refs[index]
	d := model.Download{Plugin: hit.Plugin, Ref: release.Ref, Artist: hit.Artist, Title: hit.Title,
		Barcode: short(release.Barcode), Tracks: hit.Tracks, Release: hit.Quality}
	if s.found.aim == betterCopy {
		d.Quality, d.Note.Anyway = model.QualityLossless, true
	}
	_, err := s.add(d)
	return err
}

// Queue takes an album without a choice: the plugins are asked one after
// the other (P-03), for this quality. Both names are needed to tell a hit
// that fits. It returns the number of the download.
func (s *Service) Queue(artist, title string, quality model.Quality) (int64, error) {
	artist, title = strings.TrimSpace(short(artist)), strings.TrimSpace(short(title))
	if artist == "" || title == "" {
		return 0, ErrEmpty
	}
	return s.add(model.Download{Artist: artist, Title: title, Quality: quality})
}

// ReadOnly says whether downloads wait because nothing may be written.
func (s *Service) ReadOnly() bool { return s.mode == ReadOnly }

// Ready says whether a plugin could fetch an album queued by its names.
func (s *Service) Ready() bool { return len(s.inOrder()) > 0 }

// Resting says whether nothing may be fetched without the owner, see
// change.Service.
func (s *Service) Resting() (bool, error) { return s.changes.Resting() }

// CanImprove says whether a better copy of an album can be looked for: a
// track is not lossless, and a plugin can search by its names (Z-05).
func (s *Service) CanImprove(e model.Entry) bool {
	if e.Album.Artist == "" || e.Album.Title == "" || !s.Ready() {
		return false
	}
	return slices.ContainsFunc(e.Tracks, func(t model.TrackRow) bool {
		return t.Audio.Codec != "" && checks.Quality(model.Card{Codec: t.Audio.Codec}) == model.QualityLossy
	})
}

// Address queues an album by its address: the plugins are asked for it one
// after the other.
func (s *Service) Address(text string) error {
	found := address(strings.TrimSpace(text))
	if found == "" {
		return ErrAddress
	}
	_, err := s.add(model.Download{URL: found})
	return err
}

// add puts a download in line.
func (s *Service) add(d model.Download) (int64, error) {
	// Files of a download the database does not know, as an older copy was put
	// back, wait for the owner: no other gets its number.
	last, err := s.staging.Last()
	if err != nil {
		return 0, err
	}
	if err := s.downloads.Skip(last); err != nil {
		return 0, err
	}

	d.State, d.Created = model.DownloadWaiting, time.Now()
	id, err := s.downloads.Add(d)
	s.poke()
	return id, err
}

// results copies the search for a page; s.mu is held.
func (s *Service) results() Results {
	return Results{ID: s.found.id, Artist: s.found.artist, Title: s.found.title, Running: s.found.running,
		Hits: slices.Clone(s.found.hits), Failed: slices.Clone(s.found.failed), Better: s.found.aim == betterCopy}
}
