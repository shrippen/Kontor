package inbox

import (
	"cmp"
	"slices"
	"time"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// keepEarlier holds on to what an earlier search of the same files found and
// this one could not compare anew:
//
//	it could not hear ─► what was heard stays, among equals in the order of
//	                     before, which holds the preference
//	a tie             ─► its releases stay, Tied, until a search that hears
//	                     compares all of them
//
// While a tie stays open the best one is Tied too: nothing is imported by
// itself, the owner can always choose.
func keepEarlier(f *model.Found, before model.Found, candidates []model.Candidate, seen prepare.Seen, sure int) []model.Candidate {
	if seen.Unheard {
		confirm(candidates, before.Candidates)
	}

	// A tie of releases that match poorly says nothing of the right one.
	tied := func(old model.Candidate) bool { return old.Tied && match.Sure(old.Match, sure) }
	lost, open := lostOf(before.Candidates, candidates, seen.Unheard, tied)
	if seen.Unheard && slices.ContainsFunc(lost, func(c model.Candidate) bool { return c.ByFingerprint }) {
		f.Problem = "" // only the names were missing
	}
	candidates = append(candidates, lost...)

	if seen.Unheard {
		slices.SortStableFunc(candidates, func(a, b model.Candidate) int {
			return cmp.Compare(placeOf(before.Candidates, a.ReleaseID), placeOf(before.Candidates, b.ReleaseID))
		})
	}
	prepare.Rank(candidates, seen.Sound.Tracks, sure)
	if open {
		stayTied(candidates, before.Candidates, tied)
	}
	return candidates
}

// lostOf are the candidates of before that stay although the search now lacks
// them: heard ones while it cannot hear, and tied ones. open says that a tie
// of before was not compared anew.
func lostOf(before, now []model.Candidate, deaf bool, tied func(model.Candidate) bool) (lost []model.Candidate, open bool) {
	for _, old := range before {
		missing := placeOf(now, old.ReleaseID) == len(now)
		open = open || tied(old) && (missing || deaf)
		if missing && (deaf && old.ByFingerprint || tied(old)) {
			lost = append(lost, old)
		}
	}
	return lost, open
}

// stayTied marks the best candidate and those tied before.
func stayTied(candidates, before []model.Candidate, tied func(model.Candidate) bool) {
	for i, c := range candidates {
		was := func(old model.Candidate) bool { return old.ReleaseID == c.ReleaseID && tied(old) }
		candidates[i].Tied = c.Tied || i == 0 || slices.ContainsFunc(before, was)
	}
}

// confirm keeps what was heard before confirmed, where the wider search now
// only guesses it.
func confirm(candidates, before []model.Candidate) {
	for i, c := range candidates {
		known := func(old model.Candidate) bool {
			return old.ReleaseID == c.ReleaseID && old.ByFingerprint && !old.Untold
		}
		if c.Wide && slices.ContainsFunc(before, known) {
			candidates[i].Wide, candidates[i].ByFingerprint = false, true
		}
	}
}

// placeOf is where a release stands among candidates, after all of them when
// it is not there.
func placeOf(candidates []model.Candidate, release string) int {
	at := slices.IndexFunc(candidates, func(c model.Candidate) bool { return c.ReleaseID == release })
	if at < 0 {
		return len(candidates)
	}
	return at
}

// unchanged says whether the files are still those of the stored row, as far as
// can be told: a folder that was shut or odd lost the time of its last write.
func unchanged(row, now model.Found) bool {
	lost := row.Changed.Equal(time.Unix(0, 0)) && row.Files == now.Files && row.Bytes == now.Bytes
	return lost || same(row, now)
}
