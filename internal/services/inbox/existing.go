package inbox

import (
	"slices"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// There is the album of the library a folder would come in again as, with
// both sounds to compare (E-10).
type There struct {
	Folder  string      // in the library
	Release string      // the release the import would be, the owner may replace it as that
	Kind    ThereKind   // how it was found
	Old     model.Sound // what the library holds
	New     model.Sound // what the inbox folder holds; no tracks: not known, no table
}

// ThereKind says how the album of the library was found.
type ThereKind int

const (
	// ThereFolder: it lies in the folder the import would take; storing fails.
	ThereFolder ThereKind = iota
	// ThereRelease: another folder holds the same release; storing adds it twice.
	ThereRelease
)

// Twice says storing the folder would add the album a second time.
func (t There) Twice() bool { return t.Kind == ThereRelease }

// asked is a row with its preview, as there takes them.
type asked struct {
	r       Result
	planned model.Change
}

// catalogue is what there reads of the library for many rows at once.
type catalogue struct {
	ofRelease map[string][]string
	sound     map[string]model.Sound
}

// there finds the album of the library the folder's release is in
// already; see thereIn. It reads for this one row.
func (s *Service) there(r Result, planned model.Change) (*There, error) {
	cat, err := s.read([]asked{{r, planned}})
	if err != nil {
		return nil, err
	}
	return thereIn(r, planned, cat), nil
}

// read loads the catalogue for all rows in two rounds of queries (the
// folders of their releases, then the sound of every folder to look at),
// not in some per row.
func (s *Service) read(rows []asked) (catalogue, error) {
	var releases []string
	for _, row := range rows {
		if row.r.Import != "" || row.r.Bootleg {
			continue
		}
		releases = append(releases, chosen(row.r, row.planned).ReleaseID)
	}
	var cat catalogue
	var err error
	if cat.ofRelease, err = s.albums.OfReleases(releases); err != nil {
		return cat, err
	}

	var folders []string
	for _, row := range rows {
		if row.r.Import != "" || row.r.Bootleg {
			continue
		}
		folders = append(folders, tryFolders(row.r, row.planned, cat)...)
	}
	cat.sound, err = s.albums.Sounds(folders)
	return cat, err
}

// tryFolders lists the folders a row's album may be in, best first: the
// folder its import ran into, the folder the preview names, the albums
// with the release's ID.
func tryFolders(r Result, planned model.Change, cat catalogue) []string {
	return append([]string{r.Existing, target(r, planned)}, cat.ofRelease[chosen(r, planned).ReleaseID]...)
}

// target is the folder the preview names, "" if none or it is stale: a
// stale preview no longer says where the import would go.
func target(r Result, planned model.Change) string {
	if planned.ID != 0 && !r.Stale {
		return planned.Folder
	}
	return ""
}

// thereIn finds the album of the library the folder's release is in
// already: the folder its import ran into, the folder the preview names,
// or an album with the release's ID. Nil when there is none, or the
// folder was imported (the album is its own).
func thereIn(r Result, planned model.Change, cat catalogue) *There {
	if r.Import != "" || r.Bootleg {
		return nil
	}
	release := chosen(r, planned)

	for _, folder := range tryFolders(r, planned, cat) {
		old, ok := cat.sound[folder]
		if folder == "" || !ok {
			continue
		}

		kind := ThereRelease
		if folder == r.Existing || folder == target(r, planned) {
			kind = ThereFolder
		}
		return &There{Folder: folder, Release: release.ReleaseID, Kind: kind, Old: old, New: withExpected(r.Sound, release.Tracks)}
	}
	return nil
}

// withExpected is the sound of a folder with the number of tracks of the
// release it would become.
func withExpected(sound model.Sound, expected int) model.Sound {
	sound.Expected = expected
	return sound
}

// chosen is the release the row stands for: the one of the current
// preview, else the best of the search; empty when there is none.
func chosen(r Result, planned model.Change) model.Candidate {
	if planned.ID != 0 && !r.Stale && len(planned.Steps) > 0 {
		wanted := change.Wanted(planned)
		for _, c := range r.Candidates {
			if slices.Contains(wanted[model.TagReleaseID], c.ReleaseID) {
				return c
			}
		}
		if ids := wanted[model.TagReleaseID]; len(ids) > 0 {
			return model.Candidate{ReleaseID: ids[0]}
		}
	}
	if len(r.Candidates) == 0 {
		return model.Candidate{}
	}
	return r.Candidates[0]
}
