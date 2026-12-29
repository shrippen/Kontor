package books

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// Whatever is left out, however long: the looks end before the beat of the
// inbox, also when others come. The next time all is well they begin anew.
func TestLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		again := later{first: 30 * time.Second}
		looks, says := 0, some
		sleep := func(d time.Duration) { time.Sleep(d); synctest.Wait() }
		look := func() left { looks++; return says }

		again.run(look)
		sleep(24 * time.Hour)
		if looks != 6 { // at 0, 30 s, 1:30, 3:30, 7:30, 15:30
			t.Errorf("%d looks", looks)
		}
		again.run(look)
		sleep(24 * time.Hour)
		if looks != 7 {
			t.Errorf("%d looks after the beat", looks)
		}

		says = none
		again.run(look)
		says = some
		again.run(look)
		sleep(31 * time.Second)
		if looks != 10 {
			t.Errorf("%d looks, not begun anew", looks)
		}
		again.stop()
		sleep(time.Hour)
		if looks != 10 {
			t.Error("a look after the end")
		}
	})
}

// counting counts how often a book is read.
type counting struct{ n atomic.Int32 }

func (c *counting) Chapters(context.Context, string) ([]model.Chapter, error) {
	c.n.Add(1)
	return nil, nil
}

// A crash left a change running and nothing repairs it: the watch does not
// read its book over and over.
func TestWatchGivesUp(t *testing.T) {
	const folder = "auto/Audiobooks/A"
	w := newIntake(t)
	testkit.Audio(t, w.path(folder+"/1.m4b"), nil)
	w.pass(t)
	book := w.planned(t, folder, fogBook)
	if err := repos.NewChanges(w.db).Of(novels).SetState(book.Change.ID, model.StateRunning, ""); err != nil {
		t.Fatal(err)
	}
	write(t, w.path(folder+"/desc.txt"), "It is dark.")
	reads := &counting{}
	w.UseChapters(reads)

	ctx, cancel := context.WithTimeout(context.Background(), 4500*time.Millisecond)
	defer cancel()
	w.Watch(ctx)
	if n := reads.n.Load(); n != 3 { // at 0, 1 s, 3 s
		t.Errorf("read %d times in 4.5 s", n)
	}
}

// Each look of Watch is told, when it begins and when it is over (#370).
func TestOnPass(t *testing.T) {
	w := newIntake(t)
	var begun, over atomic.Int32
	w.OnPass(func() func() {
		begun.Add(1)
		return func() { over.Add(1) }
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	w.Watch(ctx)
	if begun.Load() == 0 || begun.Load() != over.Load() {
		t.Errorf("%d begun, %d over", begun.Load(), over.Load())
	}
}
