package books

import "sync"

// Progress says how far the running scan of a library is, or why the last one
// failed.
type Progress struct {
	Running bool
	Read    int // books read so far
	Total   int // books to read in this scan
	Err     string
}

// Tracker holds the Progress a run writes and pages read at once.
type Tracker struct {
	mu  sync.Mutex
	now Progress
}

// Set says how far the run is now.
func (p *Tracker) Set(now Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

// Step counts one more that is done.
func (p *Tracker) Step() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now.Read++
}

// Progress says how far the scan of a library is.
func (s *Service) Progress(library string) (Progress, error) {
	found, err := s.shelf(library)
	if err != nil {
		return Progress{}, err
	}
	return found.progress.Get(), nil
}

// Get is how far the run is.
func (p *Tracker) Get() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now
}
