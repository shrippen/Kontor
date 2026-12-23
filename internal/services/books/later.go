package books

import (
	"sync"
	"time"

	"kontor/internal/files/watch"
)

// later repeats a look that left a book out: what moved it may end without
// another write to the inbox. The pause doubles each time, 30 s, 1 min, 2 min,
// up to the beat of watch.Follow, which goes on from there. It waits beside
// that, so a new book is seen meanwhile.
type later struct {
	first time.Duration

	mu    sync.Mutex // one look at a time
	pause time.Duration
	timer *time.Timer
	over  bool
}

func (l *later) run(look func() left) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over {
		return
	}
	if l.timer != nil {
		l.timer.Stop()
	}
	if look() == none {
		l.pause = 0
		return
	}
	l.pause = min(max(l.first, 2*l.pause), watch.Every)
	if l.pause < watch.Every {
		l.timer = time.AfterFunc(l.pause, func() { l.run(look) })
	}
}

// stop ends it, once a look that runs is done.
func (l *later) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.over = true
	if l.timer != nil {
		l.timer.Stop()
	}
}
