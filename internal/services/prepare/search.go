package prepare

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Seen is what a search tells of the folder itself.
type Seen struct {
	Sound   model.Sound   // its sound (E-10)
	Albums  []model.Group // the albums its files belong to (E-12)
	Unheard bool          // see model.Found
	// Ungrouped means the group of the best release was to ask for further
	// editions and did not answer, or not for all of them.
	Ungrouped bool
}

// AlbumsOf tells which albums the files of an inbox folder belong to.
func (p *Planner) AlbumsOf(folder string) ([]model.Group, error) {
	found, err := scan.Folder(p.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return nil, err
	}
	return p.PartsOf(folder, found.Tracks)
}

// PartsOf is AlbumsOf for the tracks already read.
func (p *Planner) PartsOf(folder string, tracks []model.Track) ([]model.Group, error) {
	names, err := scan.Names(p.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		return nil, err
	}
	return match.Parts(folder, tracks, names), nil
}

// Look finds the releases an inbox folder may be, best match first, and
// tells what the folder holds. source is the page it comes from, "" for none;
// unread why that could not be read.
func (p *Planner) Look(ctx context.Context, folder string, source string, unread error, fresh Freshness) ([]model.Candidate, Seen, error) {
	found, err := p.album(folder)
	if err != nil {
		return nil, Seen{}, &folderError{err}
	}
	info := Seen{Sound: model.SoundOf(found.Tracks, 0)}
	if info.Albums, err = p.PartsOf(folder, found.Tracks); err != nil {
		return nil, Seen{}, &folderError{err}
	}

	tags := found.Tracks[0].Tags
	artist := wrkit.Get(tags, model.TagAlbumArtist)
	if artist == "" {
		artist = wrkit.Get(tags, model.TagArtist)
	}
	query := model.Query{Artist: artist, Album: wrkit.Get(tags, model.TagAlbum), Tracks: len(found.Tracks)}
	// Tags without names are no search, but the sound may still be known.
	candidates, err := p.candidates(ctx, folder, source, unread, query, fresh)
	nameless := errors.Is(err, ErrNoNames)
	if err != nil && !nameless {
		return nil, info, err
	}
	unnamed := err
	if !nameless && len(candidates) == 0 {
		if candidates, err = p.wider(ctx, query, found.Tracks, fresh); err != nil {
			return nil, info, err
		}
	}

	match.Order(found.Tracks)
	releases := map[string]model.Release{}
	if err := p.score(ctx, found.Tracks, candidates, fresh, releases); err != nil {
		return nil, info, err
	}
	heard, unheard, err := p.heardCandidates(ctx, folder, found.Tracks, query, candidates, fresh, releases)
	if err != nil {
		return nil, info, err
	}
	info.Unheard = unheard
	// Heard now, a file may be told that was not: the match of those scored
	// before is that of the assignment a preview will take (E-16).
	reweigh(found.Tracks, candidates, releases)
	candidates = append(candidates, heard...)
	if nameless && len(candidates) == 0 {
		return nil, info, unnamed
	}

	if candidates, info.Ungrouped, err = p.choose(ctx, candidates, found.Tracks, releases, fresh); err != nil {
		return nil, info, err
	}
	return candidates, info, nil
}

// Rank sorts the candidates for a folder of so many tracks: best match first,
// the unscored last. The score counts no missing or extra track, so among
// equals the closer number of tracks wins: for 12 files the album of 12 before
// the deluxe edition of 27. Then the one its source names. With a guess of the
// wider search among them a sure one goes first: only the first is imported.
func Rank(candidates []model.Candidate, have, sure int) {
	slices.SortStableFunc(candidates, ranked(candidates, have, sure))
}

// ranked is the order of Rank among these candidates. Equal editions lacking
// a track come after a whole one, as do those only the sound told.
func ranked(candidates []model.Candidate, have, sure int) func(a, b model.Candidate) int {
	guessed := slices.ContainsFunc(candidates, func(c model.Candidate) bool { return c.Wide })
	behind := func(c model.Candidate) int {
		if guessed && !fits(c, sure) {
			return 1
		}
		return 0
	}
	return func(a, b model.Candidate) int {
		unscored := func(c model.Candidate) int { return min(len(c.Unscored), 1) }
		off := func(c model.Candidate) int { return max(c.Tracks-have, have-c.Tracks) }
		return cmp.Or(cmp.Compare(unscored(a), unscored(b)), cmp.Compare(behind(a), behind(b)), cmp.Compare(b.Match, a.Match), cmp.Compare(off(a), off(b)),
			cmp.Compare(a.Missing, b.Missing), falseFirst(a.Untold, b.Untold))
	}
}

// score scores each release against the folder's tags, each file as the
// track match assigns it, else in playing order. One that does not load (no
// audio tracks, merged away) stays, unscored.
func (p *Planner) score(ctx context.Context, tracks []model.Track, candidates []model.Candidate, fresh Freshness, loaded map[string]model.Release) error {
	for i, c := range candidates {
		release, err := p.release(ctx, c.ReleaseID, fresh)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !lasting(err) {
			return err // a score missing only for now would be kept
		}
		if err != nil {
			slog.Warn("score release", "id", c.ReleaseID, "err", err)
			candidates[i].Unscored = err.Error()
			continue
		}
		loaded[c.ReleaseID] = release
		candidates[i] = completed(c, release)
		weigh(&candidates[i], tracks, release)
		candidates[i].Missing = max(len(release.Tracks)-len(tracks), 0)
	}
	return nil
}

// reweigh scores the candidates whose releases are loaded again.
func reweigh(tracks []model.Track, candidates []model.Candidate, loaded map[string]model.Release) {
	for i, c := range candidates {
		if release, ok := loaded[c.ReleaseID]; ok {
			weigh(&candidates[i], tracks, release)
		}
	}
}

// weigh scores a release against the folder's tags and keeps what differs.
func weigh(c *model.Candidate, tracks []model.Track, release model.Release) {
	files, stands := assigned(tracks, release)
	c.Match, c.Unlike = wrkit.Similarity(files, release), wrkit.Differs(files, release, stands...)
	c.Unlike.Order = slices.Contains(stands, wrkit.Unplaced)
}

// assigned is the folder's tags in the order of the release's tracks as
// match assigns them, or in playing order when it cannot. A track the
// folder lacks gets the album's tags without artist and title, which
// count for nothing in the score (E-09). The stands say which is which.
func assigned(tracks []model.Track, release model.Release) ([]model.Tags, []wrkit.Stand) {
	order, err := match.Assign(tracks, release.Tracks)
	if err != nil {
		return tagsOf(tracks), slices.Repeat([]wrkit.Stand{wrkit.Unplaced}, len(tracks))
	}

	out, stands := make([]model.Tags, len(order)), make([]wrkit.Stand, len(order))
	for t, f := range order {
		if f != match.NoFile {
			out[t] = tracks[f].Tags
			continue
		}
		stands[t] = wrkit.Absent
		out[t] = maps.Clone(tracks[0].Tags)
		delete(out[t], model.TagTitle)
		delete(out[t], model.TagArtist)
	}
	return out, stands
}

func tagsOf(tracks []model.Track) []model.Tags {
	out := make([]model.Tags, len(tracks))
	for i, track := range tracks {
		out[i] = track.Tags
	}
	return out
}

// lasting says whether a release fails to load for good: MusicBrainz does
// not know it (merged away) or it has no audio tracks. Any other failure
// (busy, refused, gone) may be over at the next try.
func lasting(err error) bool {
	return errors.Is(err, musicbrainz.ErrNotFound) || errors.Is(err, wrkit.ErrNoTracks)
}

// SureOne says whether one release is sure.
func SureOne(c model.Candidate, sure int) bool { return !c.Tied && fits(c, sure) }

// fits says whether a release matches well enough to be sure, a tie aside:
// the order of candidates must not hang on a tie.
func fits(c model.Candidate, sure int) bool {
	return c.Unscored == "" && c.Missing == 0 && !c.Untold && !c.Wide && match.Sure(c.Match, sure)
}
