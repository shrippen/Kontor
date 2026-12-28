package web

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// previewStep says how much making a preview is what there is to do with a
// folder of the music.
type previewStep string

const (
	stepAside  previewStep = ""       // there is one, or something else comes first
	stepMake   previewStep = "make"   // the next step, with the release as found
	stepChoose previewStep = "choose" // the next step, once the release is chosen
)

// Next says it of a row.
func (r inboxRow) Next() previewStep {
	m := r.Music
	switch {
	case r.Current(), m.Problem != "", m.There != nil, !m.Bootleg && len(m.Candidates) == 0:
		return stepAside
	case !m.Bootleg && !m.Sure && len(m.Choices) > 1:
		return stepChoose
	}
	return stepMake
}

// Current says whether a preview of the row is there or being made.
func (r inboxRow) Current() bool {
	m := r.Music
	return m.Computing || m.Queued || len(m.Plan) > 0 && !m.Stale
}

// Tracks are how many tracks the preview brings.
func (r inboxRow) Tracks() (n int) {
	for _, step := range r.Music.Plan {
		if !step.Trashes && model.IsAudio(step.To) {
			n++
		}
	}
	return n
}

// Target is the folder of the library the preview brings the album to; "" for
// none to say, as where it only adds to a folder that is named already.
//
//	library:Bo/Fog/CD1/1.flac, library:Bo/Fog/CD2/1.flac -> Bo/Fog
func (r inboxRow) Target() (folder string) {
	if r.Music.Joins != "" {
		return ""
	}
	for _, step := range r.Music.Plan {
		rel, inLibrary := strings.CutPrefix(step.To, libraryPlace(""))
		if step.Trashes || !inLibrary || !model.IsAudio(rel) {
			continue
		}
		folder = shared(cmp.Or(folder, path.Dir(rel)), path.Dir(rel))
	}
	return folder
}

// shared is the folder two folders lie in, "" for the top.
func shared(a, b string) string {
	for a != "." && a != b && !strings.HasPrefix(b, a+"/") {
		a = path.Dir(a)
	}
	if a == "." {
		return ""
	}
	return a
}

// Unfold says whether the files of a preview hold something to object to.
func (r inboxRow) Unfold() bool {
	return slices.ContainsFunc(r.Music.Plan, func(step change.StepView) bool { return step.DropsImages })
}
