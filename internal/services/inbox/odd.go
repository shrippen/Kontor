package inbox

import (
	"errors"
	"strings"

	"kontor/internal/files/scan"
)

// oddProblem begins the problem of a folder with a pipe, socket or device in
// it; the file follows.
const oddProblem = "no ordinary file: "

// problemOf is what a failed search keeps as the problem of its folder.
func problemOf(err error) string {
	if odd, ok := errors.AsType[*scan.OddError](err); ok {
		return oddProblem + odd.File
	}
	return err.Error()
}

// Odd is the file in the folder that is a pipe, socket or device, or "".
func (r Result) Odd() string {
	file, ok := strings.CutPrefix(r.Problem, oddProblem)
	if !ok {
		return ""
	}
	return file
}
