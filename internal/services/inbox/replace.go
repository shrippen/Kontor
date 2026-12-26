package inbox

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// ErrNoThere means the library holds no album the folder could replace:
// none of its release, none in the folder it would come in, or it is
// imported or a bootleg.
var ErrNoThere = model.Unavailable("the library holds no album this folder could replace")

// ErrNested means the album to replace has an album of its own in a
// subfolder: replacing would take that one along.
var ErrNested = model.Unavailable("the album to replace has another album in a subfolder")

// ErrInside means the new album would lie inside the one it replaces or
// around it: its undo would not find the old place empty.
var ErrInside = model.Unavailable("the new album would lie inside or around the one it replaces")

// PreviewMode says what the import of a folder does with an album of the
// library that is there already (E-10).
type PreviewMode int

const (
	// PreviewAdd imports the folder as it is; the album there stays.
	PreviewAdd PreviewMode = iota
	// PreviewReplace also puts the album there in the trash, in the same
	// change: only the owner may ask for it, never auto.
	PreviewReplace
	// PreviewJoin copies only the tracks the album there lacks into its
	// folder and leaves what lies there: only the owner, never auto.
	PreviewJoin
)

// PreviewReplace is Preview that replaces the album the page of the inbox
// names for the folder, for the owner. The folder needs a stored search,
// which the running server makes. An empty release is the one the page
// names; another is refused (ErrNoThere).
func (s *Service) PreviewReplace(ctx context.Context, folder, releaseID string) (Preview, error) {
	return s.previewThere(ctx, folder, releaseID, PreviewReplace)
}

// previewThere is a preview of the owner that does something with the
// album the page names for the folder.
func (s *Service) previewThere(ctx context.Context, folder, releaseID string, mode PreviewMode) (Preview, error) {
	if _, err := s.known(folder); err != nil {
		return Preview{}, fmt.Errorf("%w: kontor serve searches the inbox folders, try again once it has", err)
	}
	there, err := s.thereOf(folder)
	if err != nil {
		return Preview{}, err
	}
	if there == nil {
		return Preview{}, ErrNoThere
	}

	if releaseID == "" {
		releaseID = there.Release
	}
	if id, ok := musicbrainz.ReleaseID(releaseID); !ok || id != there.Release {
		return Preview{}, fmt.Errorf("%w: the page names release %s", ErrNoThere, there.Release)
	}
	return s.preview(ctx, folder, there.Release, model.OriginOwner, mode, there.Folder)
}

// confirm makes sure the album the page names for the folder now is old,
// the one the owner saw and asked to replace or complete, as the release
// release; no other is touched.
func (s *Service) confirm(folder, old, release string) error {
	there, err := s.thereOf(folder)
	if err != nil {
		return err
	}
	if there == nil || there.Folder != old {
		return ErrNoThere
	}
	if there.Release != release {
		return fmt.Errorf("%w: the page names release %s", ErrNoThere, there.Release)
	}
	return nil
}

// thereOf is the album of the library an import of the folder may replace
// or complete, as the page of the inbox shows it. Nil for a bootleg: the
// page only warns of its album, it is no release of that one.
func (s *Service) thereOf(folder string) (*There, error) {
	if isBootleg(folder) {
		return nil, nil
	}
	f, err := s.known(folder)
	if err != nil {
		return nil, err
	}
	r := Result{Found: f}
	if _, r.Import, err = s.changes.Tried(folder); err != nil {
		return nil, err
	}
	planned, err := s.offer(&r)
	if err != nil {
		return nil, err
	}
	cat, err := s.read([]asked{{r, planned}})
	if err != nil {
		return nil, err
	}
	return thereIn(r, planned, cat), nil
}

// replacing adds to an import the steps that put the album old in the
// trash: every file of its folder, also those Kontor does not know. The new
// album may not lie inside it or around it, or its undo would not find the
// old place empty.
func (s *Service) replacing(planned model.Change, old string) (model.Change, error) {
	if inside(planned.Folder, old) || inside(old, planned.Folder) {
		return model.Change{}, fmt.Errorf("%w: %s and %s", ErrInside, old, planned.Folder)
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

// inside says whether folder lies below parent.
func inside(folder, parent string) bool { return strings.HasPrefix(folder, parent+"/") }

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
	return s.sums(folder, names)
}

// sums is held for the files named, by their names below the folder.
func (s *Service) sums(folder model.Place, names []string) ([]plan.Held, error) {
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
