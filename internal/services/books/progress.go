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

// progress is the Progress a scan writes and pages read at once.
type progress struct {
	mu  sync.Mutex
	now Progress
}

func (p *progress) set(now Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

// step counts one more book.
func (p *progress) step() {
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
	found.progress.mu.Lock()
	defer found.progress.mu.Unlock()
	return found.progress.now, nil
}
