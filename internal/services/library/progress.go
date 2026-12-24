package library

import (
	"sync"
	"time"
)

// Progress says how far the running scan is, or how the last one ended.
type Progress struct {
	Running bool
	Read    int // albums read so far
	Total   int // albums to read in this scan
	Ended   time.Time
	Result  Result
	Err     string // why the last scan failed, or ""
}

// progress is the Progress a scan writes and pages read at once.
type progress struct {
	mu    sync.Mutex
	now   Progress
	whole bool // the last scan that ended went well
}

func (p *progress) start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = Progress{Running: true, Ended: p.now.Ended, Result: p.now.Result}
}

func (p *progress) reading(read, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now.Read, p.now.Total = read, total
}

func (p *progress) end(result Result, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now.Running, p.now.Ended, p.now.Result, p.now.Err = false, time.Now(), result, ""
	p.whole = err == nil
	if err != nil {
		p.now.Err = err.Error()
	}
}

// Progress says how far the running scan is, or how the last one ended.
func (s *Service) Progress() Progress {
	s.progress.mu.Lock()
	defer s.progress.mu.Unlock()
	return s.progress.now
}

// Partial says whether the music may not be read in full: no scan has ended
// yet, or the last one failed. A scan that runs does not change that.
func (s *Service) Partial() bool {
	s.progress.mu.Lock()
	defer s.progress.mu.Unlock()
	return !s.progress.whole
}
