package inbox

import (
	"sync"

	"kontor/internal/services/jobs"
)

// backlog is what the asks that wait share: a retry for its time (retry.go), an
// ask for the inbox (parked.go). Each keeps its rows in a queue of its own of
// the journal, and for both the newest ask for a folder wins.
type backlog struct {
	// asking is held from looking for a newer ask until the own one is queued or
	// kept: by a click, a tick, a job that parks and a returning inbox. So
	// nothing older lands behind a click. Of the locks here it comes after
	// storing, which a failed preview holds, and before all others.
	asking sync.Mutex

	mu      sync.Mutex   // guards journal; never held for the disk
	journal jobs.Journal // nil: a restart forgets what waits
}

func (b *backlog) keepIn(journal jobs.Journal) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.journal = journal
}

// rows is where the waiting asks are kept, nil if nowhere.
func (b *backlog) rows() jobs.Journal {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.journal
}
