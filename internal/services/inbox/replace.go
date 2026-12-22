package inbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// ErrNoThere means the library holds no album the folder could replace:
// none of its release, none in the folder it would come in, or it is
// imported or a bootleg.
var ErrNoThere = errors.New("the library holds no album this folder could replace")

// ErrNested means the album to replace has an album of its own in a
// subfolder: replacing would take that one along.
var ErrNested = errors.New("the album to replace has another album in a subfolder")

// PreviewMode says what the import of a folder does with an album of the
// library that is there already (E-10).
type PreviewMode int

const (
	// PreviewAdd imports the folder as it is; the album there stays.
	PreviewAdd PreviewMode = iota
	// PreviewReplace also puts the album there in the trash, in the same
	// change: only the owner may ask for it, never auto.
	PreviewReplace
)

// PreviewReplace is Preview that replaces the album of the library the
// folder's release is in already, for the owner.
func (s *Service) PreviewReplace(ctx context.Context, folder, releaseID string) (Preview, error) {
	return s.preview(ctx, folder, releaseID, model.OriginOwner, PreviewReplace)
}

// thereOf is there for one folder, as the page of the inbox shows it.
func (s *Service) thereOf(folder string) (*There, error) {
	f, err := s.known(folder)
	if err != nil {
		return nil, err
	}
	r := Result{Found: f, Bootleg: isBootleg(folder)}
	if _, r.Import, err = s.changes.Tried(folder); err != nil {
		return nil, err
	}
	planned, err := s.offer(&r)
	if err != nil {
		return nil, err
	}
	return s.there(r, planned)
}

// replacing adds to an import the steps that put the album it replaces in
// the trash: every file of its folder, also those Kontor does not know.
func (s *Service) replacing(planned model.Change, folder string, wishes []plan.Wish) (model.Change, error) {
	if isBootleg(folder) {
		return model.Change{}, ErrNoThere
	}
	found, err := s.matches.All()
	if err != nil {
		return model.Change{}, err
	}
	there, err := s.albums.OfRelease(wrkit.Get(wishes[0].Tags, model.TagReleaseID))
	if err != nil {
		return model.Change{}, err
	}

	// The order of there: the folder its import ran into, the folder this
	// import goes to, then another album of the release.
	old, err := s.heldIn(append([]string{found[folder].Existing, planned.Folder}, there...)...)
	if err != nil {
		return model.Change{}, err
	}
	if old == "" {
		return model.Change{}, ErrNoThere
	}
	if err := s.alone(old); err != nil {
		return model.Change{}, err
	}

	held, err := s.held(model.Place{Root: model.RootLibrary, Rel: old})
	if err != nil {
		return model.Change{}, err
	}
	return plan.Replace(planned, old, held, time.Now())
}

// alone refuses a folder with an album of its own below it: a change
// covers the replaced folder and the new one, no more.
func (s *Service) alone(folder string) error {
	nested, err := s.albums.Below(folder)
	if err != nil {
		return err
	}
	if len(nested) > 0 {
		return fmt.Errorf("%w: %s", ErrNested, nested[0])
	}
	return nil
}

// held lists every file below a folder with its hash.
func (s *Service) held(folder model.Place) ([]plan.Held, error) {
	names, err := scan.Names(s.folders, folder)
	if err != nil {
		return nil, err
	}

	out := make([]plan.Held, 0, len(names))
	for _, name := range names {
		sum, err := scan.SumAt(s.folders, model.Place{Root: folder.Root, Rel: folder.Rel + "/" + name})
		if err != nil {
			return nil, err
		}
		out = append(out, plan.Held{Name: name, Sum: sum})
	}
	return out, nil
}

// heldIn returns the first of the library folders that is in the
// catalogue, "" if none is.
func (s *Service) heldIn(folders ...string) (string, error) {
	sounds, err := s.albums.Sounds(folders)
	if err != nil {
		return "", err
	}
	for _, folder := range folders {
		if _, ok := sounds[folder]; folder != "" && ok {
			return folder, nil
		}
	}
	return "", nil
}
