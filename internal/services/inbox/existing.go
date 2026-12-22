package inbox

import (
	"errors"
	"slices"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// There is the album of the library a folder would come in again as, with
// both sounds to compare (E-10).
type There struct {
	Folder string      // in the library
	Kind   ThereKind   // how it was found
	Old    model.Sound // what the library holds
	New    model.Sound // what the inbox folder holds; no tracks: not known, no table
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

// there finds the album of the library the folder's release is in
// already: the folder its import ran into, the folder the preview names,
// or an album with the release's ID. Only the catalogue is read. Nil
// when there is none, or the folder was imported (the album is its own).
func (s *Service) there(r Result, planned model.Change) (*There, error) {
	if r.Import != "" || r.Bootleg {
		return nil, nil
	}
	release := chosen(r, planned)
	there, err := s.albums.OfRelease(release.ReleaseID)
	if err != nil {
		return nil, err
	}

	// A stale preview no longer says where the import would go.
	target := ""
	if planned.ID != 0 && !r.Stale {
		target = planned.Folder
	}

	for _, folder := range append([]string{r.Existing, target}, there...) {
		if folder == "" {
			continue
		}
		old, err := s.albums.Sound(folder)
		if errors.Is(err, repos.ErrNoAlbum) {
			continue
		}
		if err != nil {
			return nil, err
		}

		kind := ThereRelease
		if folder == r.Existing || folder == target {
			kind = ThereFolder
		}
		return &There{Folder: folder, Kind: kind, Old: old, New: withExpected(r.Sound, release.Tracks)}, nil
	}
	return nil, nil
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
		for _, c := range r.Candidates {
			if slices.Contains(planned.Steps[0].After[model.TagReleaseID], c.ReleaseID) {
				return c
			}
		}
		if ids := planned.Steps[0].After[model.TagReleaseID]; len(ids) > 0 {
			return model.Candidate{ReleaseID: ids[0]}
		}
	}
	if len(r.Candidates) == 0 {
		return model.Candidate{}
	}
	return r.Candidates[0]
}
