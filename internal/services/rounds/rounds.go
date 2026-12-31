// Package rounds asks an outside service about one thing after the other:
// who is due, when to leave the service for this round, and whether it is
// disturbed. It asks nobody itself and reads no clock.
//
//	Due ─► Each ─► ask ─► Answered · Failed · Skipped · Halt
package rounds

import (
	"slices"
	"time"

	"kontor/internal/repos"
)

// giveUp failures in a row take a service for gone until the next round.
const giveUp = 3

// Reply is how one ask went.
type Reply int

const (
	Answered Reply = iota
	Failed
	Skipped // nobody was asked
	Halt    // the service takes no more asks: a refused key, a spent day
)

// Each asks about the items in turn, until a Halt, giveUp failures in a row or
// an error of ask. The service is disturbed if the round was cut short, or
// something failed and nothing was answered; fewer than giveUp failures in a
// row among answers are none.
func Each[T any](items []T, ask func(T) (Reply, error)) (disturbed bool, _ error) {
	answered, failed, inRow := false, false, 0
	for _, item := range items {
		reply, err := ask(item)
		if err != nil {
			return false, err
		}
		switch reply {
		case Answered:
			answered, inRow = true, 0
		case Failed:
			failed = true
			inRow++
		case Halt:
			return true, nil
		}
		if inRow == giveUp {
			return true, nil
		}
	}
	return failed && !answered, nil
}

// Waits is how long after an ask the next one is due.
type Waits struct {
	Answered time.Duration // the answer counts that long
	Failed   time.Duration
}

// Due are the items to ask about now: those never asked first, then those
// asked longest ago, so that some that always fail do not keep the others from
// their turn. Items asked at the same time stay in their order.
func Due[T any](items []T, id func(T) string, tried map[string]repos.Tried, waits Waits, now time.Time) []T {
	out := slices.DeleteFunc(slices.Clone(items), func(item T) bool {
		last, ever := tried[id(item)]
		wait := waits.Answered
		if !last.OK {
			wait = waits.Failed
		}
		return ever && now.Sub(last.At) < wait
	})
	slices.SortStableFunc(out, func(a, b T) int { return tried[id(a)].At.Compare(tried[id(b)].At) })
	return out
}
