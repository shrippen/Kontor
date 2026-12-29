package prepare

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// mostEditions is how many releases of the best one's group a search loads
// beside its hits: each costs a request.
const mostEditions = 5

// grouped is what the group of the best release adds to a search.
type grouped struct {
	more   []model.Candidate
	beyond []model.Edition // left unloaded, titled as the best one; the preferred first
	failed bool            // it was to ask and did not answer for all
}

// choose puts the candidates for a folder in order, best first: by Rank, and
// among those it holds equal by the owner's preference (E-07). The best one's
// group is asked for editions the search did not return; ungrouped says that
// this failed.
func (p *Planner) choose(ctx context.Context, candidates []model.Candidate, tracks []model.Track, loaded map[string]model.Release, fresh Freshness) (out []model.Candidate, ungrouped bool, err error) {
	Rank(candidates, len(tracks), p.rules.Sure)
	if len(candidates) == 0 {
		return candidates, false, nil
	}
	order := match.Prefer(tracks[0].Tags, p.rules.Prefer)

	group, err := p.group(ctx, candidates, tracks, order, loaded, fresh)
	if err != nil {
		return nil, false, err
	}
	candidates = append(candidates, group.more...)
	p.settle(candidates, tracks, order, loaded, group.beyond)
	return candidates, group.failed, nil
}

// group scores editions of the best candidate's release group that are not
// among the candidates and have as many tracks as the folder: those titled as
// the best one first, as others match worse, and of these the preferred ones. Only for a best one that matches enough to be taken. A failure
// costs these editions, not the search.
func (p *Planner) group(ctx context.Context, candidates []model.Candidate, tracks []model.Track, order func(a, b model.Edition) int, loaded map[string]model.Release, fresh Freshness) (grouped, error) {
	best := candidates[0]
	release, ok := loaded[best.ReleaseID]
	if !ok || best.Wide || best.Untold || !match.Sure(best.Match, p.rules.Sure) {
		return grouped{}, nil
	}
	id := wrkit.Get(release.Tracks[0].Tags, model.TagReleaseGroupID)
	if id == "" {
		return grouped{}, nil
	}
	editions, err := p.editions(ctx, id, fresh)
	if err != nil {
		slog.Warn("ask for the editions of a release group", "group", id, "err", err)
		return grouped{failed: true}, ctx.Err()
	}
	confirmed(candidates, editions, len(tracks))

	editions = slices.DeleteFunc(editions, func(e model.Edition) bool {
		known := func(c model.Candidate) bool { return c.ReleaseID == e.ID }
		return e.Tracks != len(tracks) || slices.ContainsFunc(candidates, known)
	})
	facts, err := musicbrainz.EditionOf(release)
	if err != nil {
		return grouped{}, err
	}
	title := wrkit.TitleKey(facts.Title) // as the score, which looks past signs and case
	other := func(e model.Edition) bool { return wrkit.TitleKey(e.Title) != title }
	slices.SortStableFunc(editions, func(a, b model.Edition) int {
		return cmp.Or(falseFirst(other(a), other(b)), order(a, b))
	})
	asked := min(mostEditions, len(editions))
	more := make([]model.Candidate, 0, asked)
	for _, e := range editions[:asked] {
		more = append(more, model.Candidate{ReleaseID: e.ID})
	}
	if err := p.score(ctx, tracks, more, fresh, loaded); err != nil {
		slog.Warn("score the editions of a release group", "group", id, "err", err)
		return grouped{failed: true}, ctx.Err()
	}

	// One that does not load has no name to show.
	more = slices.DeleteFunc(more, func(c model.Candidate) bool { return c.Unscored != "" })
	for i, c := range more {
		more[i] = described(c, loaded[c.ReleaseID].Tracks[0].Tags)
	}
	return grouped{more: more, beyond: slices.DeleteFunc(editions[asked:], other)}, nil
}

// confirmed counts a guess of the wider search that the group names, with as
// many tracks as the folder, as an edition of the best one: not Wide any more.
func confirmed(candidates []model.Candidate, editions []model.Edition, tracks int) {
	for i, c := range candidates {
		named := func(e model.Edition) bool { return e.ID == c.ReleaseID && e.Tracks == tracks }
		if c.Wide && slices.ContainsFunc(editions, named) {
			candidates[i].Wide = false
		}
	}
}

// settle orders the candidates, and marks the best ones Tied, sure or not, when
// they are as good and as much preferred but written otherwise. Among those
// written alike the smallest ID goes first. beyond are editions of the group
// not loaded, the preferred first.
func (p *Planner) settle(candidates []model.Candidate, tracks []model.Track, order func(a, b model.Edition) int, loaded map[string]model.Release, beyond []model.Edition) {
	editions := map[string]model.Edition{}
	for id, release := range loaded {
		edition, err := musicbrainz.EditionOf(release)
		if err != nil {
			slog.Warn("tell an edition apart", "err", err)
		}
		editions[id] = edition
	}
	rank := ranked(candidates, len(tracks), p.rules.Sure)
	compare := func(a, b model.Candidate) int {
		return cmp.Or(rank(a, b), falseFirst(!a.BySource, !b.BySource), order(editions[a.ReleaseID], editions[b.ReleaseID]))
	}
	slices.SortStableFunc(candidates, compare)

	equal := 1
	for equal < len(candidates) && compare(candidates[0], candidates[equal]) == 0 {
		equal++
	}
	top := candidates[:equal]
	if equal < len(candidates) && rank(candidates[0], candidates[equal]) == 0 && candidates[0].BySource == candidates[equal].BySource {
		// What put these first: the files naming them, or else the preference.
		named := match.Named(tracks[0].Tags)(editions[candidates[0].ReleaseID], editions[candidates[equal].ReleaseID]) != 0
		for i := range top {
			top[i].Named, top[i].Preferred = named, !named
		}
	}
	differs := func(c model.Candidate) bool { return !p.alike(tracks, loaded[top[0].ReleaseID], loaded[c.ReleaseID]) }
	// One left unloaded that is preferred as much may be written otherwise.
	unseen := len(beyond) > 0 && !top[0].BySource && order(beyond[0], editions[top[0].ReleaseID]) <= 0
	if !unseen && !slices.ContainsFunc(top, differs) {
		slices.SortStableFunc(top, func(a, b model.Candidate) int { return strings.Compare(a.ReleaseID, b.ReleaseID) })
		return
	}
	// All of them: whoever goes first later stays tied.
	for i := range top {
		top[i].Tied = true
	}
}

// alike says whether the files would be written the same as either release.
func (p *Planner) alike(tracks []model.Track, a, b model.Release) bool {
	return slices.EqualFunc(p.written(tracks, a), p.written(tracks, b), func(x, y model.Tags) bool {
		return maps.EqualFunc(x, y, slices.Equal)
	})
}

// written are the tags the files would have as this release, after the owner's
// tag rules and without the IDs of MusicBrainz. Paths are made from these.
func (p *Planner) written(tracks []model.Track, release model.Release) []model.Tags {
	files, _ := assigned(tracks, release)
	out := make([]model.Tags, min(len(files), len(release.Tracks)))
	for i := range out {
		want := p.rules.Tags.Wish(files[i], p.rules.Tags.OfferGenres(release.Tracks[i].Tags, ""))
		p.rules.Tags.OwnGenres(files[i], want, "")
		out[i] = plan.Merge(files[i], want)
		maps.DeleteFunc(out[i], func(name string, _ []string) bool {
			return strings.HasPrefix(name, "MUSICBRAINZ_") && strings.HasSuffix(name, "ID")
		})
	}
	return out
}

// falseFirst orders two yes or no: no before yes.
func falseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
