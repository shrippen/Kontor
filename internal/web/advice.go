package web

import (
	"slices"

	"kontor/internal/services/bookcare"
)

// pickScreen is how many books fill a screen: a longer list has its button
// below it too.
const pickScreen = 6

// Reasons whose advice has cases.
const (
	whyTaken   bookcare.FixWhy = "taken"
	whyParts   bookcare.FixWhy = "parts"
	whySeveral bookcare.FixWhy = "several"
	whyMixed   bookcare.FixWhy = "mixed"
	whyFull    bookcare.FixWhy = "full"
)

// cases are what may be behind a reason; the texts are care.case.<case>. All of
// a reason are told: which one holds, only the owner can tell.
var cases = map[bookcare.FixWhy][]string{
	whyTaken:   {"taken.offered", "taken.listed", "taken.swapped", "taken.title", "taken.rule", "taken.copy", "parts.m4b", "parts.join"},
	whyParts:   {"parts.own", "parts.m4b", "parts.join"},
	whySeveral: {"several.other", "several.parts", "several.whole"},
	whyMixed:   {"mixed.many", "mixed.one"},
	whyFull:    {"full.audio", "full.own", "full.rest"},
}

// advised are the books left out for one reason, with its advice.
type advised struct {
	Why   bookcare.FixWhy
	Intro bool // care.why.<why> says more than the cases do
	Cases []string
	Books []waiter
}

// waiter is a book that is left out, or files that hold some back.
type waiter struct {
	bookcare.FixSkip
	Late   bool             // the last run left it out, the list would offer it
	Beside *bookcare.Holdup // the files, then all else is empty
}

func (w waiter) isOf(folder string) bool {
	return w.Folder == folder || w.Beside != nil && slices.Contains(w.Beside.Books, folder)
}

// Long says whether the list of books to put right is longer than a screen.
func (d fixData) Long() bool { return max(len(d.Folders), len(d.Texts)) > pickScreen }

// waitingOf lists what waits: first the files that hold books back, then the other books,
// those of one reason together.
func waitingOf(late, left []bookcare.FixSkip) (out []waiter) {
	for _, one := range slices.Concat(bookcare.Holdups(late), bookcare.Holdups(left)) {
		out = append(out, waiter{Beside: &one})
	}
	var whys []bookcare.FixWhy // in the order the reasons come up
	byWhy := map[bookcare.FixWhy][]waiter{}
	add := func(list []bookcare.FixSkip, late bool) {
		for _, one := range list {
			if one.Beside != nil {
				continue
			}
			if byWhy[one.Why] == nil {
				whys = append(whys, one.Why)
			}
			byWhy[one.Why] = append(byWhy[one.Why], waiter{FixSkip: one, Late: late})
		}
	}
	add(late, true)
	add(left, false)
	for _, why := range whys {
		out = append(out, byWhy[why]...)
	}
	return out
}

// Beside are the files on this page that hold books back.
func (d fixData) Beside() (out []bookcare.Holdup) {
	for _, one := range d.waits {
		if one.Beside != nil {
			out = append(out, *one.Beside)
		}
	}
	return out
}

// Advice gathers the books left out by reason, so that the page gives each advice
// once. Those that files hold back have their own.
func (d fixData) Advice() (out []advised) {
	for _, one := range d.waits {
		if one.Beside != nil {
			continue
		}
		if len(out) == 0 || out[len(out)-1].Why != one.Why {
			out = append(out, advised{Why: one.Why, Intro: one.Why != whySeveral && one.Why != whyMixed, Cases: cases[one.Why]})
		}
		last := &out[len(out)-1]
		last.Books = append(last.Books, one)
	}
	return out
}
