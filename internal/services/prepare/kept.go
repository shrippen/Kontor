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
	for _, kept := range k.tags {
		for _, tag := range plan.KeptNames(kept) {
			k.keep(tag, now, want)
		}
	}
}

// keep puts the album's own values of one tag into the wish.
func (k protected) keep(tag string, now, want model.Tags) {
	values := k.valuesFor(tag, plan.Merge(now, want))
	for name := range want {
		if plan.SameTag(name, tag) {
			delete(want, name)
		}
	}
	if len(values) > 0 {
		want[tag] = values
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
