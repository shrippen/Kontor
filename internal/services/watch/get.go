package watch

import (
	"cmp"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/model"
)

const (
	// A failed download gets another try after tryAgain, until tryFor after
	// the first.
	tryAgain = 24 * time.Hour
	tryFor   = 30 * 24 * time.Hour
)

// ErrNoRelease means an artist has no such release, as far as it was asked,
// or no name to look for.
var ErrNoRelease = model.NotFound("this artist has no such release")

// fetchNew hands the new releases of artists watched that way to the
// downloads once their day is sure (B-02). One that failed is tried again
// each day for a while: a source often has an album later than its day. One
// the owner deleted stays away. Without a source all wait for a later pass:
// a download nobody can fetch would only lie there. So they do while Kontor
// rests: a copy of the database that was put back lacks what came since.
func (s *Service) fetchNew(now time.Time) error {
	if ready, err := s.ready(); !ready || err != nil {
		return err
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return err
	}
	_, fresh, _, _, err := s.news(credits, now)
	if err != nil {
		return err
	}

	// Held to the end: a click on the page must not come between the list
	// of what was handed over and what follows from it.
	s.handing.Lock()
	defer s.handing.Unlock()

	handed, err := s.store.Fetched()
	if err != nil {
		return err
	}
	for _, n := range fresh {
		artist := n.By.Name // as without the label that has it too
		if n.By.Kind != model.WatchArtist {
			artist = cmp.Or(n.Group.Artist, artist)
		}
		if !n.Out || n.By.Mode != model.WatchFetch || artist == n.By.ID { // no name to ask for yet
			continue
		}
		if h, known := handed[n.Group.ID]; known {
			if !failedLately(h, n.By.Quality, now) {
				continue
			}
			if err := s.again(h, artist, n.Group, n.By.Quality, now); err != nil {
				return err
			}
			continue
		}
		if err := s.fetch(artist, n.Group, n.By.Quality, now); err != nil {
			return err
		}
	}
	return nil
}

// ready says whether what seems to lack may be fetched now: the owner has let
// Kontor, there is a source, and it does not lie in a folder nobody may look into.
func (s *Service) ready() (bool, error) {
	if resting, err := s.getter.Resting(); resting || err != nil {
		return false, err
	}
	if !s.getter.Ready() {
		return false, nil
	}
	shut, err := s.albums.Shut()
	if shut = shut.Told(); len(shut) > 0 {
		slog.Warn("no new release is fetched while folders of the library cannot be read", "folders", shut)
	}
	return len(shut) == 0, err
}

// fetch queues a release and keeps that it did. In between, a crash fetches
// it twice at worst; the downloads see what the library has.
func (s *Service) fetch(artist string, g model.ReleaseGroup, quality model.Quality, now time.Time) error {
	id, err := s.getter.Queue(artist, g.Title, quality)
	if err != nil {
		return err
	}
	return s.store.SetFetched(g.ID, id, now)
}

// again gives a failed download another try; wanted in another quality by
// now, it is a download of its own.
func (s *Service) again(h model.Handed, artist string, g model.ReleaseGroup, quality model.Quality, now time.Time) error {
	if h.Quality != quality {
		return s.fetch(artist, g, quality, now)
	}
	return s.getter.Retry(h.Download)
}

// failedLately says whether a download is due for another try. An album the
// library has in that quality will be there tomorrow too.
func failedLately(h model.Handed, quality model.Quality, now time.Time) bool {
	if h.State != model.DownloadFailed || h.Have && h.Quality == quality {
		return false
	}
	return now.Sub(h.Ended) >= tryAgain && now.Sub(h.At) < tryFor
}

// Fetch hands one release of an artist to the downloads, in the quality of
// the artist's profile if there is one. Asked again, a failed download gets
// another try and one that is there stays.
func (s *Service) Fetch(artistID, groupID string) error {
	page, err := s.Discography(artistID)
	if err != nil {
		return err
	}
	if page.Name == artistID {
		return ErrNoRelease
	}

	// Looking up and queueing are one step: of requests at once, the first
	// queues and the others find its download.
	s.handing.Lock()
	defer s.handing.Unlock()

	handed, err := s.store.Fetched()
	if err != nil {
		return err
	}
	h := handed[groupID]
	if h.State != "" && h.State != model.DownloadFailed {
		return nil
	}

	quality := model.QualityLossless
	watched, err := s.store.All()
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(watched, func(w model.Watched) bool { return w.ID == artistID }); i >= 0 {
		quality = watched[i].Quality
	}

	for _, section := range page.Sections {
		for _, work := range section.Works {
			if work.Group.ID != groupID {
				continue
			}
			artist := cmp.Or(work.Group.Artist, page.Name)
			if h.State == model.DownloadFailed {
				return s.again(h, artist, work.Group, quality, time.Now())
			}
			return s.fetch(artist, work.Group, quality, time.Now())
		}
	}
	return ErrNoRelease
}
