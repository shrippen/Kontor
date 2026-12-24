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
	Inbox  int // folders and books that wait there
	News   int // releases that are out and not hidden
	Upkeep int // albums, books and folders with a finding
}

// Sources are the services that count. Several for one number add up.
type Sources struct {
	Inbox, News, Upkeep []func() (int, error)

	// Unsure names what the counts hang on that is not in the database.
	Unsure func() string
}

// Service remembers the counts until something is written.
type Service struct {
	pulse  *repos.Pulse
	unsure func() string
	now    func() time.Time

	inbox, news, upkeep number
}

// New returns the service; it counts when first asked.
func New(pulse *repos.Pulse, from Sources) *Service {
	return &Service{pulse: pulse, unsure: from.Unsure, now: time.Now,
		inbox: number{count: from.Inbox}, news: number{count: from.News}, upkeep: number{count: from.Upkeep}}
}

// state is what a count holds for; the day, as releases come out on one.
type state struct {
	beat   int64
	day    string
	unsure string
}

// Counts are the numbers now, counted anew only after a change.
func (s *Service) Counts() (Counts, error) {
	beat, err := s.pulse.Beat()
	if err != nil {
		return Counts{}, err
	}
	at := state{beat: beat, day: s.now().Format(model.DateFormat), unsure: s.unsure()}

	var out Counts
	for _, one := range []struct {
		from *number
		to   *int
	}{{&s.inbox, &out.Inbox}, {&s.news, &out.News}, {&s.upkeep, &out.Upkeep}} {
		if *one.to, err = one.from.get(at, s.now); err != nil {
			return Counts{}, err
		}
	}
	return out, nil
}

// number is one count and how long it holds.
type number struct {
	count []func() (int, error)

	mu    sync.Mutex
	known bool
	last  int
	at    state
	until time.Time // no new count before, see calm
}

func (n *number) get(at state, now func() time.Time) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	start := now()
	if n.known && (n.at == at || start.Before(n.until)) {
		return n.last, nil
	}

	sum := 0
	for _, count := range n.count {
		one, err := count()
		if err != nil {
			return 0, err
		}
		sum += one
	}
	n.known, n.last, n.at = true, sum, at
	if took := now().Sub(start); took > quick {
		n.until = start.Add(took + calm*took)
	}
	return sum, nil
}
