package inbox

import (
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// keptProblem begins the problem of a folder with a misnamed file that keeps
// its name and takes no tags; format and file follow: "mp4+hidden/01.mp3".
const keptProblem = "keeps its ending: "

// Kept names the file whose ending keeps the folder from being imported, or nil.
func (r Result) Kept() *change.KeptError {
	rest, ok := strings.CutPrefix(r.Problem, keptProblem)
	if !ok {
		return nil
	}
	// A format holds no slash.
	format, file, _ := strings.Cut(rest, "/")
	return &change.KeptError{File: file, Format: model.FileFormat(format)}
}

// oldProblem begins the problem of a folder whose preview, made before, would
// write into a misnamed file; the file follows.
const oldProblem = "the preview is out of date: "

// OldPreview names the file that made an old preview be refused, or "".
func (r Result) OldPreview() string {
	file, ok := strings.CutPrefix(r.Problem, oldProblem)
	if !ok {
		return ""
	}
	return file
}

// unfitProblem begins the problem of a folder with a file that writing would
// lose a tag of; file and tag follow: "01.m4a/MOOD:2".
const unfitProblem = "a tag would be lost: "

// Unfit is a file and the tag of it that writing would lose.
type Unfit struct{ File, Tag string }

// Unfit names what keeps the folder's import from being written, or nil.
func (r Result) Unfit() *Unfit {
	rest, ok := strings.CutPrefix(r.Problem, unfitProblem)
	if !ok {
		return nil
	}
	// A file name holds no slash, a tag may.
	file, tag, _ := strings.Cut(rest, "/")
	return &Unfit{file, tag}
}
