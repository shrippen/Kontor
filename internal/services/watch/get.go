package watch

import (
	"cmp"
	"errors"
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
var ErrNoRelease = errors.New("this artist has no such release")

// fetchNew hands the new releases of artists watched that way to the
// downloads once their day is sure (B-02). One that failed is tried again
// each day for a while: a source often has an album later than its day. One
// the owner deleted stays away. Without a source all wait for a later pass:
// a download nobody can fetch would only lie there.
func (s *Service) fetchNew(now time.Time) error {
	if !s.getter.Ready() {
		return nil
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return err
	}
	_, fresh, _, _, err := s.news(credits, now)
	if err != nil {
		return err
	}

	handed, err := s.store.Fetched()
	if err != nil {
		return err
	}
	for _, n := range fresh {
		if !n.Out || n.By.Mode != model.WatchFetch {
			continue
		}
		if h, known := handed[n.Group.ID]; known {
			if !failedLately(h, now) {
				continue
			}
			if err := s.getter.Retry(h.Download); err != nil {
				return err
			}
			continue
		}
		if err := s.fetch(cmp.Or(n.Group.Artist, n.By.Name), n.Group, n.By.Quality, now); err != nil {
			return err
		}
	}
	return nil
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

// failedLately says whether a download is due for another try.
func failedLately(h model.Handed, now time.Time) bool {
	return h.State == model.DownloadFailed && now.Sub(h.Ended) >= tryAgain && now.Sub(h.At) < tryFor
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
	handed, err := s.store.Fetched()
	if err != nil {
		return err
	}
	if h := handed[groupID]; h.State == model.DownloadFailed {
		return s.getter.Retry(h.Download)
	} else if h.State != "" {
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
			if work.Group.ID == groupID {
				return s.fetch(cmp.Or(work.Group.Artist, page.Name), work.Group, quality, time.Now())
			}
		}
	}
	return ErrNoRelease
}
