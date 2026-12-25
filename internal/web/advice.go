package web

import (
	"slices"

	"kontor/internal/services/books"
)

// pickScreen is how many books fill a screen: a longer list has its button
// below it too.
const pickScreen = 6

// Reasons whose advice has cases.
const (
	whyTaken   books.FixWhy = "taken"
	whyParts   books.FixWhy = "parts"
	whySeveral books.FixWhy = "several"
	whyMixed   books.FixWhy = "mixed"
	whyFull    books.FixWhy = "full"
)

// cases are what may be behind a reason; the texts are care.case.<case>. All of
// a reason are told: which one holds, only the owner can tell.
var cases = map[books.FixWhy][]string{
	whyTaken:   {"taken.offered", "taken.listed", "taken.swapped", "taken.title", "taken.rule", "taken.copy", "parts.m4b", "parts.join"},
	whyParts:   {"parts.own", "parts.m4b", "parts.join"},
	whySeveral: {"several.other", "several.parts", "several.whole"},
	whyMixed:   {"mixed.many", "mixed.one"},
	whyFull:    {"full.audio", "full.own", "full.rest"},
}

// advised are the books left out for one reason, with its advice.
type advised struct {
	Why   books.FixWhy
	Intro bool // care.why.<why> says more than the cases do
	Cases []string
	Books []waiter
}

// waiter is a book that is left out.
type waiter struct {
	books.FixSkip
	Late bool // the last run left it out, the list would offer it
}

// Long says whether the list of books to put right is longer than a screen.
func (d fixData) Long() bool { return max(len(d.Folders), len(d.Texts)) > pickScreen }

// Advice gathers the books left out by reason, so that the page gives each advice
// once. Those that files hold back have their own.
func (d fixData) Advice() (out []advised) {
	add := func(left []books.FixSkip, late bool) {
		for _, one := range left {
			if one.Beside != nil {
				continue
			}
			i := slices.IndexFunc(out, func(a advised) bool { return a.Why == one.Why })
			if i < 0 {
				i, out = len(out), append(out, advised{Why: one.Why, Intro: one.Why != whySeveral && one.Why != whyMixed, Cases: cases[one.Why]})
			}
			out[i].Books = append(out[i].Books, waiter{FixSkip: one, Late: late})
		}
	}
	add(d.Late, true)
	add(d.Left, false)
	return out
}
