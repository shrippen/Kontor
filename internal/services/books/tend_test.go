package books

import (
	"errors"
	"sync"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// orderRounds is how often two orders are placed at once: without a shared lock
// they pass each other in some rounds only.
const orderRounds = 50

// Two orders at the same time start one run: the other is told it is not now.
func TestOrdersAtOnce(t *testing.T) {
	for name, takesBack := range map[string]bool{"two runs": false, "a run and taking one back": true} {
		t.Run(name, func(t *testing.T) {
			w, begin := fixable(t, map[string]string{"A": "\xfc"})
			begin()
			if err := w.AskTexts(novels, w.picks(t)); err != nil {
				t.Fatal(err)
			}
			if got := w.ended(t); got != "1 of 1" {
				t.Fatal(got)
			}
			done, err := w.changes[novels].List(1)
			if err != nil || len(done) != 1 {
				t.Fatal(done, err)
			}
			testkit.Audio(t, w.annPath("B/a.m4b"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
			write(t, w.annPath("B/desc.txt"), "\xfc")
			w.rescan(t)

			w.restart(t)
			w.holding(t) // the run that starts stays in the queue
			w.rescan(t)

			picks := w.picks(t)
			texts := func() error { return w.AskTexts(novels, picks) }
			other := texts
			if takesBack {
				other = func() error { return w.AskBack(novels, done[0].Run) }
			}
			for round := range orderRounds {
				one, two := atSameTime(texts, other)
				if one != nil {
					one, two = two, one
				}
				if one != nil || !errors.Is(two, ErrNotNow) {
					t.Fatalf("round %d: %v and %v", round, one, two)
				}
				w.StopFix(novels)
			}
		})
	}
}

// atSameTime calls both at once and returns what they said.
func atSameTime(first, second func() error) (one, two error) {
	var done sync.WaitGroup
	start := make(chan struct{})
	for _, call := range []struct {
		ask func() error
		out *error
	}{{first, &one}, {second, &two}} {
		done.Go(func() {
			<-start
			*call.out = call.ask()
		})
	}
	close(start)
	done.Wait()
	return one, two
}

// A scan that fails is followed by no look around the books; one that goes well
// is.
func TestLookAfterScan(t *testing.T) {
	w := newIntake(t)
	inbox := w.in.Inbox
	inbox.Looks = inbox.Fixes
	w.UseInbox(inbox)
	w.holding(t) // a look that is asked for stays in the queue

	refused := errors.New("not now")
	if _, err := w.Scan(t.Context(), novels, func(func() error) error { return refused }); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if looking, err := w.Looking(novels); looking || err != nil {
		t.Errorf("after a failed scan: %v %v", looking, err)
	}
	w.rescan(t)
	if looking, err := w.Looking(novels); !looking || err != nil {
		t.Errorf("after a scan: %v %v", looking, err)
	}
}
