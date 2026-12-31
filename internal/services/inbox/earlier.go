package inbox

import (
	"cmp"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// keepEarlier holds on to what an earlier search of the same files found, for
// a search that is not complete; a complete one stands for itself. It is not
// complete when
//
//	the group of the best release did not answer, or
//	it could not hear although what was found before rests on the sound
//
// Then what was heard stays, and so do the releases of a tie that would be sure
// without it, Tied, as is the best one: the owner chooses. Among equals the order
// of before, which holds the preference, stays only where a heard one is added.
func keepEarlier(f *model.Found, before model.Found, candidates []model.Candidate, seen prepare.Seen, sure int) []model.Candidate {
	byEar := func(c model.Candidate) bool { return c.ByFingerprint }
	deaf := seen.Unheard && slices.ContainsFunc(before.Candidates, byEar)
	if !deaf && !seen.Ungrouped {
		return candidates
	}
	if deaf {
		confirm(candidates, before.Candidates)
	}

	tied := func(c model.Candidate) bool {
		return c.Tied && isHit(model.Found{Candidates: []model.Candidate{c}}, sure)
	}
	open, added := slices.ContainsFunc(before.Candidates, tied), false
	for _, old := range before.Candidates {
		heard := deaf && old.ByFingerprint
		if placeOf(candidates, old.ReleaseID) < len(candidates) || !heard && !tied(old) {
			continue
		}
		candidates = append(candidates, old)
		if heard {
			f.Problem, added = model.FolderProblem{}, true // only the names were missing
		}
	}

	if added {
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
