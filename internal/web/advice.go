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

// Cases that the books of a list can rule out.
const (
	caseOffered = "taken.offered"
	caseListed  = "taken.listed"
	caseSwapped = "taken.swapped"
)

// cases are what may be behind a reason; the texts are care.case.<case>.
var cases = map[books.FixWhy][]string{
	whyTaken:   {caseOffered, caseListed, caseSwapped, "taken.title", "taken.rule", "taken.copy", "parts.m4b", "parts.join"},
	whyParts:   {"parts.own", "parts.m4b", "parts.join"},
	whySeveral: {"several.other", "several.parts", "several.whole"},
	whyMixed:   {"mixed.many", "mixed.one"},
	whyFull:    {"full.audio", "full.own", "full.rest"},
}

// advised are the books left out for one reason, with its advice.
type advised struct {
	Why   books.FixWhy
	Intro bool     // care.why.<why> says more than the cases do
	Cases []string // those the books do not rule out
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
				i, out = len(out), append(out, advised{Why: one.Why, Intro: one.Why != whySeveral && one.Why != whyMixed})
			}
			out[i].Books = append(out[i].Books, waiter{FixSkip: one, Late: late})
		}
	}
	add(d.Late, true)
	add(d.Left, false)

	for i := range out {
		out[i].Cases = d.possible(out[i])
	}
	return out
}

// possible are the cases of a reason without those that none of its books can be:
// there is no other book to move first, none to look up here, none lies crosswise.
func (d fixData) possible(a advised) []string {
	offered, left := map[string]bool{}, map[string]books.FixSkip{}
	for _, fix := range d.Folders {
		offered[fix.Folder] = true
	}
	for _, one := range slices.Concat(d.Late, d.Left) {
		left[one.Folder] = one
	}
	inWay := func(fits func(book waiter, other string) bool) bool {
		return slices.ContainsFunc(a.Books, func(book waiter) bool {
			return slices.ContainsFunc(book.By, func(other string) bool { return fits(book, other) })
		})
	}

	return slices.DeleteFunc(slices.Clone(cases[a.Why]), func(c string) bool {
		switch c {
		case caseOffered:
			return !inWay(func(_ waiter, other string) bool { return offered[other] })
		case caseListed:
			return !inWay(func(_ waiter, other string) bool { _, ok := left[other]; return ok })
		case caseSwapped:
			return !inWay(func(book waiter, other string) bool {
				one, ok := left[other]
				return ok && one.Want == book.Folder && book.Want == other
			})
		}
		return false
	})
}
