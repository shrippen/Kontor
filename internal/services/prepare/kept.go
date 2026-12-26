package prepare

import (
	"slices"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// protected are the fields of the album an import replaces or completes that
// MusicBrainz may not write (T-03), with that album's tracks.
type protected struct {
	applies bool // the import writes a proposal over an album that is there
	tags    []string
	tracks  []model.Track
}

// protectedIn reads the protected fields of the album in old. Without a
// release nothing comes from MusicBrainz.
func (p *Planner) protectedIn(mode PreviewMode, releaseID, old string) (protected, error) {
	if releaseID == "" || mode != PreviewReplace && mode != PreviewJoin {
		return protected{}, nil
	}
	tags, err := p.albums.Kept(old)
	if err != nil || len(tags) == 0 {
		return protected{applies: err == nil}, err
	}
	found, err := scan.Here(p.folders, model.Place{Root: model.RootLibrary, Rel: old})
	return protected{applies: true, tags: tags, tracks: found.Tracks}, err
}

// apply puts the album's own values into the wish of a track: what all its
// tracks share, else that of the track with the same number. Without one the
// file keeps what it has.
func (k protected) apply(now, want model.Tags) {
	free := plan.Merge(now, want) // the track without protection
	for _, kept := range k.tags {
		names := plan.KeptNames(kept)
		track := plan.Merge(now, want)
		var either []string // of the field of one value or the list
		for _, tag := range names {
			if values := k.valuesFor(tag, track); len(values) > 0 {
				either = values
				break
			}
		}
		// The list of the file stays where it fits the album anyway.
		if k.fits(names, now, free) {
			drop(want, names[1])
			names = names[:1]
		}
		for _, tag := range names {
			k.keep(tag, either, now, want)
		}
	}
}

// keep puts the album's own values of one tag into the wish. Where the album
// lacks the tag and the file has it, it gets either, that of the other of the
// two, so that no other name stays.
func (k protected) keep(tag string, either []string, now, want model.Tags) {
	values := k.valuesFor(tag, plan.Merge(now, want))
	if len(values) == 0 && len(wrkit.Values(now, tag)) > 0 {
		values = either
	}
	drop(want, tag)
	if len(values) > 0 {
		want[tag] = values
	}
}

// fits says whether the file's list may stay: the album has the one value and
// no list, and the track would get that very value without protection, as
// "A feat. B" beside the list "A", "B". names are those of plan.KeptNames.
func (k protected) fits(names []string, now, track model.Tags) bool {
	if len(names) < 2 {
		return false
	}
	one, list := names[0], names[1]
	kept := k.valuesFor(one, track)
	return len(kept) > 0 && len(k.valuesFor(list, track)) == 0 && len(wrkit.Values(now, list)) > 0 &&
		slices.Equal(kept, wrkit.Values(track, one))
}

func drop(tags model.Tags, tag string) {
	for name := range tags {
		if plan.SameTag(name, tag) {
			delete(tags, name)
		}
	}
}

func (k protected) valuesFor(tag string, track model.Tags) []string {
	var shared []string
	alike := true
	for i, old := range k.tracks {
		values := wrkit.Values(old.Tags, tag)
		if i == 0 {
			shared = values
		}
		alike = alike && slices.Equal(values, shared)
	}
	if alike {
		return shared
	}

	for _, old := range k.tracks {
		if sameSpot(old, track) {
			return wrkit.Values(old.Tags, tag)
		}
	}
	return nil
}

// sameSpot says whether a track of the old album has the disc and number a
// file is to get.
func sameSpot(old model.Track, want model.Tags) bool {
	spot := func(tags model.Tags) position {
		return position{max(wrkit.Number(tags, model.TagDisc), 1), wrkit.Number(tags, model.TagTrack)}
	}
	at := spot(want)
	return at.number != 0 && spot(old.Tags) == at
}
