package inbox

import (
	"kontor/internal/model"
	"kontor/internal/services/change"
)

// Kept names the misnamed file that keeps its name and takes no tags, and so
// keeps the folder from being imported, or nil.
func (r Result) Kept() *change.KeptError {
	if r.Problem.Kind != model.ProblemEnding {
		return nil
	}
	return &change.KeptError{File: r.Problem.File, Format: model.FileFormat(r.Problem.Text)}
}

// OldPreview names the misnamed file a preview, made before, would write into,
// or "".
func (r Result) OldPreview() string { return r.Problem.Names(model.ProblemOutdated) }

// Unfit is a file and the tag of it that writing would lose.
type Unfit struct{ File, Tag string }

// Unfit names what keeps the folder's import from being written, or nil.
func (r Result) Unfit() *Unfit {
	if r.Problem.Kind != model.ProblemUnfit {
		return nil
	}
	return &Unfit{r.Problem.File, r.Problem.Text}
}
