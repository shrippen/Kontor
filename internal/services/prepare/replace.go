package prepare

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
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

// replacing adds to an import the steps that put the album old in the
// trash: every file of its folder, also those Kontor does not know. The new
// album may not lie inside it or around it, or its undo would not find the
// old place empty.
func (p *Planner) replacing(ctx context.Context, planned model.Change, old string) (model.Change, error) {
	if inside(planned.Folder, old) || inside(old, planned.Folder) {
		return model.Change{}, fmt.Errorf("%w: %s and %s", ErrInside, old, planned.Folder)
	}
	if err := p.Alone(old); err != nil {
		return model.Change{}, err
	}

	held, err := p.Held(ctx, model.Place{Root: model.RootLibrary, Rel: old})
	if err != nil {
		return model.Change{}, err
	}
	return plan.Replace(planned, old, held, time.Now())
}

// inside says whether folder lies below parent.
func inside(folder, parent string) bool { return strings.HasPrefix(folder, parent+"/") }

// Alone refuses a folder with an album of its own below it: a change
// covers the replaced folder and the new one, no more.
func (p *Planner) Alone(folder string) error {
	nested, err := p.albums.Below(folder)
	if err != nil {
		return err
	}
	if len(nested) > 0 {
		return fmt.Errorf("%w: %s", ErrNested, nested[0])
	}
	return nil
}

// Held lists every file below a folder with its hash.
func (p *Planner) Held(ctx context.Context, folder model.Place) ([]plan.Held, error) {
	names, err := scan.Names(p.folders, folder)
	if err != nil {
		return nil, err
	}
	return change.Sums(ctx, p.folders, folder, names)
}
