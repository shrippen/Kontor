package prepare

import (
	"path"
	"slices"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// namesakes are the albums of the library %aunique tells a new album apart
// from (S-06), by the tags and extension of its first track; old is the
// folder it replaces or joins, "" for none. Left out is what may be this
// very album, which is for the owner to decide (E-10): old, the same
// release, and one in the folder the album would take whose release, or
// ours, is not known.
//
//	library "Ann/[2000] Fog" release A, new release B -> counted: suffix
//	library "Ann/[2000] Fog" release A, new release A -> left out: taken
func (p *Planner) namesakes(tags model.Tags, ext, old string) (*paths.Catalogue, error) {
	plain, err := p.rules.Paths.Track(tags, ext)
	if err != nil {
		return nil, err
	}
	release, dir := wrkit.Get(tags, model.TagReleaseID), path.Dir(plain)

	among := paths.NewCatalogue()
	err = p.albums.FirstTracks(func(folder, _ string, there model.Tags) error {
		id := wrkit.Get(there, model.TagReleaseID)
		unknown := id == "" || release == ""
		if folder == old || (!unknown && id == release) || (unknown && model.SameAnyCase(folder, dir)) {
			return nil
		}
		among.Add(folder, there)
		return nil
	})
	return among, err
}

// Renames says whether a preview of the inbox folder made now would give the
// first track of planned another place: an album of its name came in since.
func (p *Planner) Renames(folder string, planned model.Change) (bool, error) {
	found, err := p.album(folder)
	if err != nil {
		return false, err
	}
	for _, step := range planned.Steps {
		at := slices.IndexFunc(found.Tracks, func(t model.Track) bool { return t.Place == step.From })
		if step.Kind != model.StepCopy || step.To.Root != model.RootLibrary || at < 0 {
			continue
		}
		tags, ext := plan.Merge(found.Tracks[at].Tags, step.After), path.Ext(step.To.Rel)
		among, err := p.namesakes(tags, ext, "")
		if err != nil {
			return false, err
		}
		to, err := p.rules.Paths.TrackAmong(tags, ext, among, "")
		return err == nil && to != step.To.Rel, err
	}
	return false, nil
}
