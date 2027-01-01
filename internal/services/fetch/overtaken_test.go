package fetch_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

// atEnd is a log that runs a hook in the gap between the state a run stores
// and the end of that run.
type atEnd struct {
	slog.Handler
	hook func()
}

func (h atEnd) Handle(ctx context.Context, record slog.Record) error {
	if record.Message == "download ended" {
		h.hook()
	}
	return h.Handler.Handle(ctx, record)
}

// What is handed over while the run that held it still ends cannot be deleted:
// its files are on their way into the inbox.
func TestHandBeforeRunEnds(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	named, goOn := make(chan struct{}), make(chan struct{})
	var once, release sync.Once
	r.naming = func() {
		once.Do(func() { close(named) })
		<-goOn
	}
	free := func() { release.Do(func() { close(goOn) }) }

	var hand sync.Once
	handed := make(chan error, 1)
	before := slog.Default()
	slog.SetDefault(slog.New(atEnd{slog.NewTextHandler(t.Output(), nil), func() {
		hand.Do(func() { handed <- r.s.Hand(1) })
	}}))
	t.Cleanup(func() { slog.SetDefault(before) })

	r.start(key, fetch.Fetching)
	defer free() // before the rig waits for the service
	r.queue()
	_, err := r.s.Queue("Nobody", "Nothing", "")
	check(t, err)
	check(t, <-handed)
	<-named

	// The second one gets its turn only once the first run is over.
	r.until("the end of the run", func(v fetch.View) bool {
		return len(v.Past) == 1 && v.Past[0].State == model.DownloadFailed
	})
	if err := r.s.Delete(1); !errors.Is(err, fetch.ErrBusy) {
		t.Fatalf("deleted on its way into the inbox: %v", err)
	}
	free()
	r.until("the handover", func(v fetch.View) bool { return len(v.Queue) == 0 && len(v.Past) == 2 })
	if !there(r.inbox("Ann - Fog", "01.flac")) {
		t.Error("the files are not in the inbox")
	}
}
