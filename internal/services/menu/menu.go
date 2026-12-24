// Package menu counts what the menu shows on every page: what waits in the
// inbox, what is new, what needs maintenance.
package menu

import (
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// While a run writes all the time (a scan), each page would count anew. So a
// count that is not quick is good for calm times what it took: 100 ms for 1 s.
const (
	quick = 20 * time.Millisecond
	calm  = 10
)

// Counts are the numbers beside the entries of the menu.
type Counts struct {
	Inbox  int            // folders and books that wait there
	News   int            // releases that are out and not hidden
	Upkeep int            // albums, books and folders with a finding
	Books  map[string]int // of Upkeep the books, by library
}

// Sources are the services that count. Several for one number add up.
type Sources struct {
	Inbox, News, Upkeep []func() (int, error)
	Books               func() (map[string]int, error)

	// Unsure names what the counts hang on that is not in the database.
	Unsure func() string
}

// Need is how exact the numbers are to be.
type Need string

const (
	Roughly Need = "roughly" // a slow count may be a moment old, see calm
	Exactly Need = "exactly" // for a page that lists what is counted
)

// Service remembers the counts until something is written.
type Service struct {
	pulse  *repos.Pulse
	unsure func() string
	now    func() time.Time

	inbox, news, upkeep number[int]
	books               number[map[string]int]
}

// New returns the service; it counts when first asked.
func New(pulse *repos.Pulse, from Sources) *Service {
	return &Service{pulse: pulse, unsure: from.Unsure, now: time.Now, inbox: number[int]{count: sum(from.Inbox)},
		news: number[int]{count: sum(from.News)}, upkeep: number[int]{count: sum(from.Upkeep)}, books: number[map[string]int]{count: from.Books}}
}

// sum makes one count of several.
func sum(counts []func() (int, error)) func() (int, error) {
	return func() (int, error) {
		all := 0
		for _, count := range counts {
			one, err := count()
			if err != nil {
				return 0, err
			}
			all += one
		}
		return all, nil
	}
}

// state is what a count holds for; the day, as releases come out on one.
type state struct {
	beat   int64
	day    string
	unsure string
}

// Counts are the numbers now, counted anew only after a change.
func (s *Service) Counts(need Need) (out Counts, err error) {
	beat, err := s.pulse.Beat()
	if err != nil {
		return Counts{}, err
	}
	at := state{beat: beat, day: s.now().Format(model.DateFormat), unsure: s.unsure()}

	if out.Inbox, err = s.inbox.get(at, need, s.now); err != nil {
		return Counts{}, err
	}
	if out.News, err = s.news.get(at, need, s.now); err != nil {
		return Counts{}, err
	}
	if out.Upkeep, err = s.upkeep.get(at, need, s.now); err != nil {
		return Counts{}, err
	}
	if out.Books, err = s.books.get(at, need, s.now); err != nil {
		return Counts{}, err
	}
	for _, n := range out.Books {
		out.Upkeep += n
	}
	return out, nil
}

// number is one count and how long it holds.
type number[T any] struct {
	count func() (T, error)

	mu    sync.Mutex
	known bool
	last  T
	at    state
	until time.Time // no new count before, see calm
}

func (n *number[T]) get(at state, need Need, now func() time.Time) (T, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	start := now()
	if n.known && (n.at == at || need == Roughly && start.Before(n.until)) {
		return n.last, nil
	}

	last, err := n.count()
	if err != nil {
		return last, err
	}
	n.known, n.last, n.at = true, last, at
	if took := now().Sub(start); took > quick {
		n.until = start.Add(took + calm*took)
	}
	return last, nil
}
